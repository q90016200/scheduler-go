package services

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/internal/ssrf"
	"github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/rs/xid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"net/url"
	"slices"
	"strings"
)

type TaskService struct {
	db            *gorm.DB
	cronScheduler *scheduler.CronScheduler
}

func NewTaskService(db *gorm.DB, cronScheduler *scheduler.CronScheduler) *TaskService {
	return &TaskService{
		cronScheduler: cronScheduler,
		db:            db,
	}
}

// listTasksSortableFields 排序欄位白名單，避免 sortField 直接拼進 SQL 造成 injection
var listTasksSortableFields = map[string]bool{
	"name":       true,
	"created_at": true,
	"status":     true,
	"schedule":   true,
}

// listTaskGroupsSortableFields 群組排序欄位白名單，理由同 listTasksSortableFields
var listTaskGroupsSortableFields = map[string]bool{
	"name":       true,
	"created_at": true,
	"status":     true,
}

// orderBy 組出分頁列表的 ORDER BY：sortField 在白名單 allowed 內就用它（sortOrder 為 "desc" 才是 DESC，其餘 ASC），
// 否則用 fallbackField/fallbackDir。一律補上同方向的 id 當唯一的次排序鍵，否則同值的列（時間只到秒）
// 在 LIMIT/OFFSET 分頁間會重複或漏掉。欄位帶 table 前綴，避免 JOIN 時 id 等欄位語意不明
func orderBy(table string, allowed map[string]bool, sortField, sortOrder, fallbackField, fallbackDir string) string {
	field, dir := fallbackField, fallbackDir
	if allowed[sortField] {
		field, dir = sortField, "ASC"
		if sortOrder == "desc" {
			dir = "DESC"
		}
	}
	return fmt.Sprintf("%[1]s.%[2]s %[3]s, %[1]s.id %[3]s", table, field, dir)
}

// ListTasks 支持篩選、排序與分頁
func (s *TaskService) ListTasks(status, groupID, taskType, name, sortField, sortOrder string, limit, offset int) ([]models.Task, int64, error) {
	var tasks []models.Task
	query := s.db.Model(&models.Task{})

	// 篩選條件
	if status != "" {
		query = query.Where("tasks.status = ?", status)
	}
	if groupID == "none" { // 未分組
		query = query.Where("tasks.group_id IS NULL")
	} else if groupID != "" {
		query = query.Where("tasks.group_id = ?", groupID)
	}
	if taskType != "" {
		query = query.Where("tasks.type = ?", taskType)
	}
	if name != "" {
		query = query.Where("tasks.name ILIKE ?", likePattern(name))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	// 排序條件
	query = query.Order(orderBy("tasks", listTasksSortableFields, sortField, sortOrder, "created_at", "DESC"))

	// 查詢結果
	err := query.Preload("Group").Limit(limit).Offset(offset).Find(&tasks).Error
	if err != nil {
		return nil, 0, err
	}
	s.decorateNextRunAt(tasks)
	if err := s.decorateRecentResults(tasks); err != nil {
		return nil, 0, err
	}
	return tasks, total, nil
}

// GetTask 取得單一任務
func (s *TaskService) GetTask(id string) (*models.Task, error) {
	var task models.Task
	if err := s.db.Preload("Group").First(&task, "id = ?", id).Error; err != nil {
		return nil, err
	}
	one := []models.Task{task}
	s.decorateNextRunAt(one)
	if err := s.decorateRecentResults(one); err != nil {
		return nil, err
	}
	return &one[0], nil
}

// decorateRecentResults 一次查詢整批任務最近 10 次 cron 觸發的最終結果（由舊到新）。
// 對每個任務用 LATERAL 走 (task_id, started_at) 的 partial index 各取 10 筆，不必掃過全部歷史再排名
func (s *TaskService) decorateRecentResults(tasks []models.Task) error {
	if len(tasks) == 0 {
		return nil
	}
	ids := taskIDs(tasks)
	for i := range tasks {
		tasks[i].RecentResults = []string{}
	}
	var rows []struct {
		TaskID string
		Status string
	}
	err := s.db.Raw(`SELECT t.id AS task_id, r.status
FROM tasks t
CROSS JOIN LATERAL (
	SELECT l.status, l.started_at FROM task_execution_logs l
	WHERE l.task_id = t.id AND l.source = 'cron' AND l.is_final_attempt = true
	ORDER BY l.started_at DESC LIMIT 10
) r
WHERE t.id IN ?
ORDER BY t.id, r.started_at DESC`, ids).Scan(&rows).Error
	if err != nil {
		return err
	}
	byID := make(map[string][]string, len(tasks))
	for _, r := range rows { // 新到舊
		byID[r.TaskID] = append(byID[r.TaskID], r.Status)
	}
	for i := range tasks {
		res := byID[tasks[i].ID]
		slices.Reverse(res)
		if res != nil {
			tasks[i].RecentResults = res
		}
	}
	return nil
}

// decorateNextRunAt 一次從記憶體中的 cron entry 查整批任務的下次執行時間裝飾進 Task；
// 未掛上 cron job（未啟用、或註冊失敗）的任務保持 nil，前端顯示「-」
func (s *TaskService) decorateNextRunAt(tasks []models.Task) {
	nexts := scheduler.NextRunAts(s.cronScheduler, taskIDs(tasks))
	for i := range tasks {
		host, err := ssrf.TargetHost(tasks[i].Type, tasks[i].Endpoint)
		tasks[i].TargetAllowed = err == nil && ssrf.LikelyAllowed(host)
		if next, ok := nexts[tasks[i].ID]; ok {
			unix := next.Unix()
			tasks[i].NextRunAt = &unix
		}
	}
}

// taskFromReq 把 CreateTaskReq/UpdateTaskReq（同一型別）映射進 *models.Task，並套用
// TimeoutSeconds/Headers 的預設值（欄位留空時 GORM 不會套用 column default，須在這裡補上）。
// CreatedBy 只有 CreateTask 需要，由呼叫端在拿到回傳的 task 後自行補設。
func taskFromReq(id string, input models.CreateTaskReq, userName string) *models.Task {
	task := &models.Task{
		ID:                  id,
		GroupID:             input.GroupID,
		Name:                input.Name,
		Description:         input.Description,
		Schedule:            input.Schedule,
		Type:                input.Type,
		Endpoint:            input.EndPoint,
		Method:              input.Method,
		Payload:             input.Payload,
		Status:              input.Status,
		UpdatedBy:           userName,
		RetryCount:          input.RetryCount,
		RetryDelayMs:        input.RetryDelayMs,
		TimeoutSeconds:      input.TimeoutSeconds,
		Headers:             input.Headers,
		SuccessStatusCodes:  input.SuccessStatusCodes,
		NotifyFailThreshold: input.NotifyFailThreshold,
	}
	if task.TimeoutSeconds == 0 {
		task.TimeoutSeconds = models.DefaultTimeoutSeconds
	}
	if task.Headers == "" {
		task.Headers = "{}"
	}
	return task
}

// checkTaskTarget 建立/修改任務時先確認 endpoint 在允許清單上、沒有用 Host header 改目標；
// 真正的關卡在執行時（internal/ssrf、doHTTPAttempt）
func checkTaskTarget(ctx context.Context, taskType, endpoint, headers string) error {
	if taskType == "http" {
		var m map[string]string
		_ = json.Unmarshal([]byte(headers), &m) // 格式由 RestoreHeaders 檢查
		if err := models.CheckHostHeader(m); err != nil {
			return badInput{err}
		}
	}
	host, err := ssrf.TargetHost(taskType, endpoint)
	if err == nil {
		err = ssrf.CheckTarget(ctx, host)
	}
	if err != nil {
		return badInput{err}
	}
	return nil
}

// checkHeaders headers 是還原遮罩後的 JSON
func checkHeaders(taskType, headers string) error {
	var m map[string]string
	_ = json.Unmarshal([]byte(headers), &m) // 格式由 RestoreHeaders 檢查
	if err := models.CheckHeaders(taskType, m); err != nil {
		return badInput{err}
	}
	return nil
}

// sameTarget 新舊 endpoint 是否指向同一個目標：http 比對協定、主機、埠號（路徑可以不同），rpc 比對整個 endpoint。
// 無法解析或寫法不同（例如補上 :443）一律當成不同，頂多要使用者重填 header
func sameTarget(oldType, oldEndpoint, newType, newEndpoint string) bool {
	if oldType != newType {
		return false
	}
	if newType != "http" {
		return oldEndpoint == newEndpoint
	}
	o, err1 := url.Parse(oldEndpoint)
	n, err2 := url.Parse(newEndpoint)
	return err1 == nil && err2 == nil && o.Scheme == n.Scheme && strings.EqualFold(o.Host, n.Host)
}

// likePattern 名稱包含 s 的 ILIKE 樣式；s 裡的 % _ \ 是一般字元，不是萬用字元
func likePattern(s string) string {
	return "%" + strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`).Replace(s) + "%"
}

// groupErr tasks 唯一的外鍵是 group_id：違反外鍵 = 群組不存在（或剛被刪掉），是輸入問題，其餘錯誤原樣回傳
func groupErr(err error) error {
	if errors.Is(err, gorm.ErrForeignKeyViolated) {
		return badInput{errors.New("群組不存在，請重新選擇")}
	}
	return err
}

func (s *TaskService) CreateTask(input models.CreateTaskReq, userName string) (*models.Task, error) {
	if err := checkTaskTarget(context.Background(), input.Type, input.EndPoint, input.Headers); err != nil {
		return nil, err
	}
	headers, err := models.RestoreHeaders(input.Headers, "")
	if err != nil {
		return nil, badInput{err}
	}
	input.Headers = headers
	if err := checkHeaders(input.Type, headers); err != nil {
		return nil, err
	}
	task := taskFromReq(xid.New().String(), input, userName)
	task.CreatedBy = userName
	if task.SignMode, task.Sign, err = taskSign(input.SignMode, input.Sign, "", models.SignConfig{}, false); err != nil {
		return nil, err
	}

	if err := s.db.Create(task).Error; err != nil {
		return nil, groupErr(err)
	}

	// 依 DB 狀態同步排程（enabled 才會註冊）
	if err := scheduler.SyncTask(s.cronScheduler, task.ID); err != nil {
		// 同步排程失敗，不留下無法排程的孤兒資料
		if delErr := s.db.Delete(&models.Task{}, "id = ?", task.ID).Error; delErr != nil {
			logger.Log.Errorf("task id: %s, 同步排程失敗後清理孤兒資料也失敗: %v", task.ID, delErr)
		}
		return nil, err
	}

	return task, nil
}

// taskUpdatableColumns UpdateTask 允許更新的欄位，排除 created_at/created_by
var taskUpdatableColumns = []string{
	"group_id", "name", "description", "schedule", "type", "endpoint", "method", "payload", "status", "updated_by",
	"retry_count", "retry_delay_ms", "timeout_seconds", "headers", "success_status_codes",
	"notify_fail_threshold",
}

// streakForThreshold 改通知門檻後的連續失敗數。通知只在「剛好等於門檻」時發，
// 還沒通知過就把門檻調到目前次數以下（例如已失敗 5 次才設 3）會永遠等不到，所以退到門檻前一次，下次失敗就通知
func streakForThreshold(streak, oldThreshold, newThreshold int) int {
	notified := oldThreshold > 0 && streak >= oldThreshold
	if newThreshold > 0 && streak >= newThreshold && !notified {
		return newThreshold - 1
	}
	return streak
}

func (s *TaskService) UpdateTask(id string, input models.UpdateTaskReq, userName string) (*models.Task, error) {
	if err := checkTaskTarget(context.Background(), input.Type, input.EndPoint, input.Headers); err != nil {
		return nil, err
	}
	// 回應裡的 headers 值是遮罩過的；送回遮罩值 = 沿用舊值
	var old models.Task
	if err := s.db.Select(append([]string{"type", "endpoint", "headers", "sign_mode", "notify_fail_threshold", "consecutive_failures"}, signColumns...)).First(&old, "id = ?", id).Error; err != nil {
		return nil, err
	}
	// 換了目標就不能沿用：否則不知道 token 的人也能把它轉送到自己的機器
	targetChanged := !sameTarget(old.Type, old.Endpoint, input.Type, input.EndPoint)
	if targetChanged {
		old.Headers = ""
	}
	headers, err := models.RestoreHeaders(input.Headers, old.Headers)
	if err != nil {
		return nil, badInput{err}
	}
	input.Headers = headers
	if err := checkHeaders(input.Type, headers); err != nil {
		return nil, err
	}
	task := taskFromReq(id, input, userName)
	if task.SignMode, task.Sign, err = taskSign(input.SignMode, input.Sign, old.SignMode, old.Sign, targetChanged); err != nil {
		return nil, err
	}

	// status 省略（空字串）時不更新該欄、沿用 DB 現值；否則 Select 會把 "" 寫進去，接著 SyncTask 取消排程
	cols := slices.Concat(taskUpdatableColumns, []string{"sign_mode"}, signColumns)
	if input.Status == "" {
		cols = slices.DeleteFunc(cols, func(c string) bool { return c == "status" })
	}
	if n := streakForThreshold(old.ConsecutiveFailures, old.NotifyFailThreshold, task.NotifyFailThreshold); n != old.ConsecutiveFailures {
		task.ConsecutiveFailures = n
		cols = append(cols, "consecutive_failures")
	}
	result := unchangedSince(s.db.Model(&models.Task{}).Where("id = ?", id), input.UpdatedAt).Select(cols).Updates(task)
	if result.Error != nil {
		return nil, groupErr(result.Error)
	}
	if result.RowsAffected == 0 {
		return nil, notUpdated(s.db.Model(&models.Task{}), id)
	}

	if err := scheduler.SyncTask(s.cronScheduler, id); err != nil {
		logger.Log.Errorf("task id: %s, SyncTask err: %v", id, err)
		return nil, err
	}
	// 重讀 DB：task 是請求映射出來的，status／created_at／group 不準
	return s.GetTask(id)
}

// ErrConflict 存檔時資料已經被別人改過，controller 回 409，訊息直接給使用者看
var ErrConflict = errors.New("conflict")

type conflict struct{ error }

func (conflict) Is(target error) bool { return target == ErrConflict }

// unchangedSince 只更新「還是使用者打開編輯時那一版」的資料（since 是當時的 updated_at，0 = 不檢查）。
// 表單會送出所有欄位，不檢查就會用舊值蓋掉別人剛改的
// ponytail: updated_at 只到秒，讀取後同一秒內的修改分不出來；真的遇到再加版本號欄位
func unchangedSince(q *gorm.DB, since int64) *gorm.DB {
	if since == 0 {
		return q
	}
	return q.Where("updated_at = ?", since)
}

// notUpdated UPDATE 沒有改到任何一列的原因：資料不存在，或被別人改過
func notUpdated(q *gorm.DB, id string) error {
	var by []string
	if err := q.Where("id = ?", id).Pluck("updated_by", &by).Error; err != nil {
		return err
	}
	if len(by) == 0 {
		return gorm.ErrRecordNotFound
	}
	return conflict{fmt.Errorf("你編輯的期間 %s 改過這筆資料，為了不蓋掉對方的修改，沒有儲存。請重新整理後再改", by[0])}
}

// UpdateTaskStatus 只切換任務啟用/停用狀態並對應 register/unregister cron job，
// 不需要像 UpdateTask 一樣送整包任務資料
func (s *TaskService) UpdateTaskStatus(id, status, userName string) (*models.Task, error) {
	var task models.Task
	// 目標不在允許清單就不給啟用：啟用了每次執行都會失敗
	if status == models.STATUS_ENABLED {
		if err := s.db.Select("type", "endpoint", "headers").First(&task, "id = ?", id).Error; err != nil {
			return nil, err
		}
		if err := checkTaskTarget(context.Background(), task.Type, task.Endpoint, task.Headers); err != nil {
			return nil, err
		}
		task = models.Task{}
	}
	// 單一 UPDATE ... RETURNING，同時回傳真正的 updated_at
	result := s.db.Model(&task).Clauses(clause.Returning{}).Where("id = ?", id).
		Updates(map[string]interface{}{"status": status, "updated_by": userName})
	if result.Error != nil {
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}

	if err := scheduler.SyncTask(s.cronScheduler, id); err != nil {
		logger.Log.Errorf("task id: %s, SyncTask err: %v", id, err)
		return nil, err
	}
	return &task, nil
}

// RunTaskNow 立即執行任務 repeat 次（間隔 intervalMs 毫秒），不受排程狀態影響，非同步執行後立刻回傳該批次的 batch id
func (s *TaskService) RunTaskNow(id string, repeat, intervalMs int) (string, error) {
	// 不走 GetTask：執行只需要任務本身，不需要 Preload("Group") 與 NextRunAt 裝飾
	var task models.Task
	if err := s.db.First(&task, "id = ?", id).Error; err != nil {
		return "", err
	}
	return scheduler.RunTaskNow(s.cronScheduler, &task, repeat, intervalMs)
}

// runBatchLogLimit GetRunBatch 最多回傳的最新紀錄筆數：批次可到上千次，每秒輪詢不能每次回整批
const runBatchLogLimit = 100

// GetRunBatch 查詢「立即執行」批次的進度：running 表示批次是否仍在跑，completed／failed 為已結束／其中失敗的呼叫數（is_final_attempt 筆數），
// logs 只含最新 runBatchLogLimit 筆（依開始時間升冪），完整紀錄請到執行紀錄頁依 batch_id 查。
// 順序不能反：必須先判斷 running 再查 completed/logs。批次 goroutine 在所有紀錄都同步寫入完成後才會從排程器的 registry 消失，
// 所以先讀到 running=false 之後再查，completed 一定是最終值。
func (s *TaskService) GetRunBatch(taskID, batchID string) (running bool, completed, failed int64, logs []models.TaskExecutionLog, err error) {
	running = scheduler.IsBatchRunning(s.cronScheduler, taskID, batchID)
	logs = []models.TaskExecutionLog{}
	q := func() *gorm.DB {
		return s.db.Model(&models.TaskExecutionLog{}).Where("task_id = ? AND batch_id = ? AND batch_id <> ''", taskID, batchID) // 後者讓 partial index idx_exec_logs_batch 一定可用
	}
	if err = q().Where("is_final_attempt = true").Select("COUNT(*), COUNT(*) FILTER (WHERE status = 'failed')").Row().Scan(&completed, &failed); err != nil {
		return
	}
	if err = q().Order("started_at DESC, id DESC").Limit(runBatchLogLimit).Find(&logs).Error; err != nil {
		return
	}
	slices.Reverse(logs)
	return
}

// ActiveRunBatch 進行中的立即執行批次（含任務名稱）
type ActiveRunBatch struct {
	scheduler.ActiveBatch
	TaskName string `json:"task_name"`
}

// ListActiveRunBatches 全站進行中的立即執行批次
func (s *TaskService) ListActiveRunBatches() ([]ActiveRunBatch, error) {
	bs := scheduler.ActiveBatches(s.cronScheduler)
	out := make([]ActiveRunBatch, len(bs))
	ids := make([]string, len(bs))
	for i, b := range bs {
		out[i].ActiveBatch = b
		ids[i] = b.TaskID
	}
	if len(ids) == 0 {
		return out, nil
	}
	var tasks []models.Task
	if err := s.db.Select("id", "name").Where("id IN ?", ids).Find(&tasks).Error; err != nil {
		return nil, err
	}
	names := make(map[string]string, len(tasks))
	for _, t := range tasks {
		names[t.ID] = t.Name
	}
	for i := range out {
		out[i].TaskName = names[out[i].TaskID]
	}
	return out, nil
}

// CancelRunNow 取消任務目前進行中的「立即執行」重複批次
func (s *TaskService) CancelRunNow(id string) error {
	return scheduler.CancelTaskRun(s.cronScheduler, id)
}

// DeleteTask 回傳被刪掉的任務（通知要寫名稱）
func (s *TaskService) DeleteTask(id string) (*models.Task, error) {
	var task models.Task
	result := s.db.Clauses(clause.Returning{}).Where("id = ?", id).Delete(&task)
	if result.Error != nil {
		logger.Log.Errorf("task id: %s, db.Delete err: %v", id, result.Error)
		return nil, result.Error
	}
	if result.RowsAffected == 0 {
		return nil, gorm.ErrRecordNotFound
	}

	s.syncTasks([]string{id})
	// 進行中的立即執行也要停，否則會繼續打已刪除的目標（最多 1000 次），紀錄還因外鍵寫不進去
	_ = s.CancelRunNow(id)

	return &task, nil
}

// ListTaskGroups 支援篩選（name 模糊比對、status）、排序與分頁
func (s *TaskService) ListTaskGroups(status, name, sortField, sortOrder string, limit, offset int) ([]models.TaskGroup, int64, error) {
	var groups []models.TaskGroup
	query := s.db.Model(&models.TaskGroup{})

	if status != "" {
		query = query.Where("status = ?", status)
	}
	if name != "" {
		query = query.Where("name ILIKE ?", likePattern(name))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	query = query.Order(orderBy("task_groups", listTaskGroupsSortableFields, sortField, sortOrder, "created_at", "DESC"))

	if err := query.Limit(limit).Offset(offset).Find(&groups).Error; err != nil {
		return nil, 0, err
	}
	// 一次查詢整頁群組的任務數（所有狀態）
	if len(groups) > 0 {
		ids := make([]string, len(groups))
		for i := range groups {
			ids[i] = groups[i].ID
		}
		var counts []struct {
			GroupID string
			N       int64
		}
		if err := s.db.Model(&models.Task{}).Where("group_id IN ?", ids).
			Select("group_id, COUNT(*) AS n").Group("group_id").Scan(&counts).Error; err != nil {
			return nil, 0, err
		}
		byID := make(map[string]int64, len(counts))
		for _, c := range counts {
			byID[c.GroupID] = c.N
		}
		for i := range groups {
			groups[i].TaskCount = byID[groups[i].ID]
		}
	}
	return groups, total, nil
}

// GetTaskGroup 取得單一任務群組
func (s *TaskService) GetTaskGroup(id string) (*models.TaskGroup, error) {
	var group models.TaskGroup
	err := s.db.First(&group, "id = ?", id).Error
	return &group, err
}

func (s *TaskService) CreateTaskGroup(input models.CreateTaskGroupReq, userName string) (*models.TaskGroup, error) {
	group := &models.TaskGroup{
		ID:          xid.New().String(),
		Name:        input.Name,
		Description: input.Description,
		Status:      input.Status,
		CreatedBy:   userName,
		UpdatedBy:   userName,
	}
	if input.Sign != nil {
		var err error
		if group.Sign, err = prepareSign(*input.Sign, ""); err != nil {
			return nil, err
		}
	}

	if err := groupNameFree(s.db, group.Name, group.ID); err != nil {
		return nil, err
	}
	if err := s.db.Create(group).Error; err != nil {
		return nil, err
	}

	return group, nil
}

// groupNameFree 同名的群組在畫面上分不出來，所以不給建立。舊資料可能已經同名，所以不用唯一索引。
// ponytail: 兩個人同一瞬間建同名群組仍可能都成功，只影響顯示；真的發生再加 advisory lock
func groupNameFree(db *gorm.DB, name, exceptID string) error {
	var n int64
	if err := db.Model(&models.TaskGroup{}).Where("name = ? AND id <> ?", name, exceptID).Count(&n).Error; err != nil {
		return err
	}
	if n > 0 {
		return badInput{fmt.Errorf("已經有名稱是「%s」的群組", name)}
	}
	return nil
}

// deactivateGroupTasksTx 在交易內把群組底下仍為 enabled 的任務批次轉為 disabled，
// 回傳被停用的任務清單（供呼叫端在交易 commit 後取消其 cron 排程）。
// 用單一 UPDATE ... RETURNING 而不是先 Find 再 Update：兩條敘述之間若有任務被別的請求改成
// enabled，Find-then-Update 會漏抓到它（UPDATE 仍會把它一併停用，但不會出現在回傳清單裡，
// 就永遠不會被 SyncTask 同步）。RETURNING 讓「哪些列被改」跟「改成什麼」在同一個敘述完成。
func (s *TaskService) deactivateGroupTasksTx(tx *gorm.DB, groupID, userName string) ([]models.Task, error) {
	var tasks []models.Task
	err := tx.Model(&tasks).
		Clauses(clause.Returning{Columns: []clause.Column{{Name: "id"}, {Name: "name"}}}).
		Where("group_id = ? AND status = ?", groupID, models.STATUS_ENABLED).
		Updates(map[string]any{"status": models.STATUS_DISABLED, "updated_by": userName}).Error
	if err != nil {
		return nil, err
	}
	return tasks, nil
}

func taskIDs(tasks []models.Task) []string {
	ids := make([]string, len(tasks))
	for i := range tasks {
		ids[i] = tasks[i].ID
	}
	return ids
}

// syncTasks 在 DB commit 之後一次同步一批任務的 cron 排程；失敗只記 log（DB 已是正確狀態，poller 會再補）
func (s *TaskService) syncTasks(ids []string) {
	if err := scheduler.SyncTasks(s.cronScheduler, ids); err != nil {
		logger.Log.Errorf("task ids: %v, SyncTasks err: %v", ids, err)
	}
}

func (s *TaskService) UpdateTaskGroup(id string, input models.UpdateTaskGroupReq, userName string) (*models.TaskGroup, error) {
	return s.saveTaskGroup(&models.TaskGroup{
		ID:          id,
		Name:        input.Name,
		Description: input.Description,
		Status:      input.Status,
		UpdatedBy:   userName,
	}, []string{"name", "description"}, input.Sign, input.UpdatedAt)
}

// UpdateTaskGroupStatus 只改狀態，不碰名稱與描述，才不會蓋掉別人同時改的
func (s *TaskService) UpdateTaskGroupStatus(id, status, userName string) (*models.TaskGroup, error) {
	return s.saveTaskGroup(&models.TaskGroup{ID: id, Status: status, UpdatedBy: userName}, nil, nil, 0)
}

// saveTaskGroup 更新 cols 列出的欄位與 updated_by；group.Status、newSign 有給才更新。停用時連動停用底下的任務。
// since 見 unchangedSince
func (s *TaskService) saveTaskGroup(group *models.TaskGroup, cols []string, newSign *models.SignConfig, since int64) (*models.TaskGroup, error) {
	id := group.ID
	var deactivated []models.Task
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// status 省略（空字串）時不更新該欄、沿用 DB 現值，理由同 UpdateTask
		cols := append(slices.Clone(cols), "updated_by")
		if group.Status != "" {
			cols = append(cols, "status")
		}
		var old models.TaskGroup
		if err := tx.First(&old, "id = ?", id).Error; err != nil {
			return err
		}
		// 名稱沒改就不檢查：本來就同名的舊群組還是要能改描述
		if slices.Contains(cols, "name") && group.Name != old.Name {
			if err := groupNameFree(tx, group.Name, id); err != nil {
				return err
			}
		}
		if newSign != nil {
			sign, err := prepareSign(*newSign, old.Sign.Secret)
			if err != nil {
				return err
			}
			group.Sign = sign
			cols = append(cols, signColumns...)
		}
		result := unchangedSince(tx.Model(&models.TaskGroup{}).Where("id = ?", id), since).
			Select(cols).
			Updates(group)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return notUpdated(tx.Model(&models.TaskGroup{}), id)
		}

		// 群組停用時連動停用底下仍為 active 的任務；改回啟用不自動恢復子任務
		if group.Status == models.STATUS_DISABLED {
			tasks, err := s.deactivateGroupTasksTx(tx, id, group.UpdatedBy)
			if err != nil {
				return err
			}
			deactivated = tasks
		}
		return nil
	})
	if err != nil {
		return nil, err
	}

	s.syncTasks(taskIDs(deactivated))

	// 重讀 DB，回應才反映沿用的 status／created_at 等現值
	return s.GetTaskGroup(id)
}

// DeleteTaskGroup 刪除群組前連動停用底下仍為 active 的任務並取消其排程，
// 回傳被停用的任務清單供 API 回應提示使用者
func (s *TaskService) DeleteTaskGroup(id, userName string) ([]models.Task, error) {
	var deactivated []models.Task
	err := s.db.Transaction(func(tx *gorm.DB) error {
		tasks, err := s.deactivateGroupTasksTx(tx, id, userName)
		if err != nil {
			return err
		}
		deactivated = tasks

		result := tx.Where("id = ?", id).Delete(&models.TaskGroup{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("task group id: %s, delete err: %w", id, err)
	}

	s.syncTasks(taskIDs(deactivated))

	return deactivated, nil
}
