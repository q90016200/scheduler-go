package controllers

import (
	"errors"
	"io"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/middleware"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/scheduler"
	"github.com/q90016200/scheduler-go/internal/services"
	"github.com/q90016200/scheduler-go/pkg/logger"
	"github.com/q90016200/scheduler-go/pkg/response"
	"github.com/q90016200/scheduler-go/pkg/utils"
)

type TaskController struct {
	services *app.AppServices
}

func NewTaskController(services *app.AppServices) *TaskController {
	return &TaskController{services: services}
}

func (ctrl *TaskController) ListTasksHandler(c *gin.Context) {
	// 提取查詢參數
	status := c.Query("status")    // 篩選條件：status
	groupID := c.Query("group_id") // 篩選條件：group_id
	name := c.Query("name")        // 篩選條件：name（模糊比對）
	taskType := c.Query("type")    // 篩選條件：type（http/rpc）

	sortField := c.Query("sort_field") // 排序字段
	sortOrder := c.Query("sort_order") // 排序方式（asc 或 desc）

	limit, offset := pageParams(c)

	// 調用 Service
	tasks, total, err := ctrl.services.TaskServices.ListTasks(status, groupID, taskType, name, sortField, sortOrder, limit, offset)
	if err != nil {
		failErr(c, err, "", "取得任務清單失敗")
		return
	}

	// 取得任務清單的邏輯
	response.Success(c, gin.H{"tasks": tasks, "total": total, "limit": limit, "offset": offset}, "成功獲取任務清單")
}

// GetTaskHandler 取得單一任務
func (ctrl *TaskController) GetTaskHandler(c *gin.Context) {
	task, err := ctrl.services.TaskServices.GetTask(c.Param("id"))
	if err != nil {
		failErr(c, err, "任務不存在", "取得任務失敗")
		return
	}

	response.Success(c, task, "成功獲取任務")
}

// CreateTaskHandler 建立任務
func (ctrl *TaskController) CreateTaskHandler(c *gin.Context) {

	// 解析並綁定請求數據到 CreateTaskReq 結構體
	var req models.CreateTaskReq
	if !bindJSON(c, &req) {
		return
	}

	// 當請求參數 status 未傳入時，預設為不啟動
	if req.Status == "" {
		req.Status = models.STATUS_DISABLED
	}

	task, err := ctrl.services.TaskServices.CreateTask(req, middleware.CurrentUser(c).UserName)
	if errors.Is(err, services.ErrBadInput) {
		response.Fail(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if err != nil {
		failInternal(c, err, "建立任務失敗")
		return
	}

	taskNotify(c, "建立了", task)
	response.Success(c, task, "任務已建立")
}

// UpdateTaskHandler 更新任務
func (ctrl *TaskController) UpdateTaskHandler(c *gin.Context) {
	// 獲取帶有 trace_id 的 logger

	var req models.UpdateTaskReq
	if !bindJSON(c, &req) {
		return
	}

	task, err := ctrl.services.TaskServices.UpdateTask(c.Param("id"), req, middleware.CurrentUser(c).UserName)
	if errors.Is(err, services.ErrBadInput) {
		response.Fail(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if err != nil {
		failErr(c, err, "任務不存在", "更新任務失敗")
		return
	}

	taskNotify(c, "修改了", task)
	response.Success(c, task, "任務已更新")
}

// UpdateTaskStatusHandler 切換任務啟用/停用狀態
func (ctrl *TaskController) UpdateTaskStatusHandler(c *gin.Context) {
	var req models.UpdateTaskStatusReq
	if !bindJSON(c, &req) {
		return
	}

	task, err := ctrl.services.TaskServices.UpdateTaskStatus(c.Param("id"), req.Status, middleware.CurrentUser(c).UserName)
	if err != nil {
		failErr(c, err, "任務不存在", "更新任務狀態失敗")
		return
	}

	taskNotify(c, "切換了", task)
	response.Success(c, task, "任務狀態已更新")
}

// RunTaskHandler 立即執行任務，可帶 repeat/interval_ms 指定重複次數與呼叫間隔；body 可省略，預設執行 1 次
func (ctrl *TaskController) RunTaskHandler(c *gin.Context) {
	log := logger.WithTrace(c)

	id := c.Param("id")

	var req models.RunTaskRequest
	if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
		log.Info(err.Error())
		response.Fail(c, http.StatusBadRequest, "參數驗證失敗", utils.FormatValidationErrors(err))
		return
	}
	if err := utils.MyValidator.Struct(req); err != nil {
		log.Info(err.Error())
		response.Fail(c, http.StatusBadRequest, "參數驗證失敗", utils.FormatValidationErrors(err))
		return
	}
	if req.Repeat == 0 {
		req.Repeat = 1
	}
	if req.IntervalMs == 0 {
		req.IntervalMs = 1000
	}

	batchID, err := ctrl.services.TaskServices.RunTaskNow(id, req.Repeat, req.IntervalMs)
	if err != nil {
		if errors.Is(err, scheduler.ErrBatchAlreadyRunning) {
			response.Fail(c, http.StatusConflict, "該任務已有執行中的批次", nil)
			return
		}
		if errors.Is(err, scheduler.ErrSchedulerClosed) {
			response.Fail(c, http.StatusServiceUnavailable, "服務正在關閉，請稍後再試", nil)
			return
		}
		if errors.Is(err, scheduler.ErrTooManyBatches) {
			response.Fail(c, http.StatusTooManyRequests, "同時執行中的批次過多，請稍後再試", nil)
			return
		}
		failErr(c, err, "任務不存在", "執行任務失敗")
		return
	}

	response.Success(c, gin.H{"task_id": id, "repeat": req.Repeat, "interval_ms": req.IntervalMs, "batch_id": batchID}, "已觸發執行")
}

// GetRunBatchHandler 查詢「立即執行」批次進度：{batch_id, running, logs}；running=false 時 logs 保證完整。
// 找不到的 batch_id（或不屬於該任務）不報 404，而是 running=false、logs 為空陣列
func (ctrl *TaskController) GetRunBatchHandler(c *gin.Context) {
	batchID := c.Param("batch_id")
	running, completed, logs, err := ctrl.services.TaskServices.GetRunBatch(c.Param("id"), batchID)
	if err != nil {
		failErr(c, err, "批次不存在", "查詢批次失敗")
		return
	}
	response.Success(c, gin.H{"batch_id": batchID, "running": running, "completed": completed, "logs": logs}, "查詢成功")
}

// ActiveRunsHandler 全站進行中的「立即執行」批次，任何登入者可看
func (ctrl *TaskController) ActiveRunsHandler(c *gin.Context) {
	bs, err := ctrl.services.TaskServices.ListActiveRunBatches()
	if err != nil {
		failInternal(c, err, "查詢進行中批次失敗")
		return
	}
	response.Success(c, bs, "查詢成功")
}

// CancelTaskRunHandler 取消任務目前進行中的「立即執行」重複批次
func (ctrl *TaskController) CancelTaskRunHandler(c *gin.Context) {
	if err := ctrl.services.TaskServices.CancelRunNow(c.Param("id")); err != nil {
		if errors.Is(err, scheduler.ErrBatchNotFound) {
			response.Fail(c, http.StatusNotFound, "找不到該任務進行中的批次", nil)
			return
		}
		failErr(c, err, "任務不存在", "取消執行失敗")
		return
	}

	response.Success(c, nil, "已取消")
}

// DeleteTaskHandler 刪除任務
func (ctrl *TaskController) DeleteTaskHandler(c *gin.Context) {
	task, err := ctrl.services.TaskServices.DeleteTask(c.Param("id"))
	if err != nil {
		failErr(c, err, "任務不存在", "刪除任務失敗")
		return
	}
	taskNotify(c, "刪除了", task)
	response.Success(c, nil, "任務已刪除")
}

// ListTaskGroupsHandler 列出所有任務群組
func (ctrl *TaskController) ListTaskGroupsHandler(c *gin.Context) {
	status := c.Query("status")
	name := c.Query("name")
	sortField := c.Query("sort_field")
	sortOrder := c.Query("sort_order")

	limit, offset := pageParams(c)

	groups, total, err := ctrl.services.TaskServices.ListTaskGroups(status, name, sortField, sortOrder, limit, offset)
	if err != nil {
		failErr(c, err, "", "取得任務群組清單失敗")
		return
	}
	response.Success(c, gin.H{"groups": groups, "total": total, "limit": limit, "offset": offset}, "成功獲取任務群組清單")
}

// GetTaskGroupHandler 取得單一任務群組
func (ctrl *TaskController) GetTaskGroupHandler(c *gin.Context) {
	group, err := ctrl.services.TaskServices.GetTaskGroup(c.Param("id"))
	if err != nil {
		failErr(c, err, "任務群組不存在", "取得任務群組失敗")
		return
	}

	response.Success(c, group, "成功獲取任務群組")
}

// CreateTaskGroupHandler 建立任務群組
func (ctrl *TaskController) CreateTaskGroupHandler(c *gin.Context) {

	// 解析並綁定請求數據到 CreateTaskGroupReq 結構體
	var req models.CreateTaskGroupReq
	if !bindJSON(c, &req) {
		return
	}

	// 當請求參數 status 未傳入時，預設為不啟動
	if req.Status == "" {
		req.Status = models.STATUS_DISABLED
	}

	if req.Sign != nil && !middleware.CurrentUser(c).IsAdmin {
		response.Fail(c, http.StatusForbidden, "只有管理員能設定群組簽名", nil)
		return
	}

	task, err := ctrl.services.TaskServices.CreateTaskGroup(req, middleware.CurrentUser(c).UserName)
	if errors.Is(err, services.ErrBadInput) {
		response.Fail(c, http.StatusBadRequest, err.Error(), nil)
		return
	}
	if err != nil {
		failInternal(c, err, "建立任務群組失敗")
		return
	}

	if req.Sign != nil && req.Sign.Secret != "" {
		securityNotify(c, "%s 建立任務群組「%s」並設定簽名密鑰", middleware.CurrentUser(c).UserName, task.Name)
	}
	response.Success(c, task, "任務群組已建立")
}

// UpdateTaskGroupHandler 更新任務群組
func (ctrl *TaskController) UpdateTaskGroupHandler(c *gin.Context) {
	// 獲取帶有 trace_id 的 logger

	var req models.UpdateTaskGroupReq
	if !bindJSON(c, &req) {
		return
	}

	if req.Sign != nil && !middleware.CurrentUser(c).IsAdmin {
		response.Fail(c, http.StatusForbidden, "只有管理員能設定群組簽名", nil)
		return
	}

	task, err := ctrl.services.TaskServices.UpdateTaskGroup(c.Param("id"), req, middleware.CurrentUser(c).UserName)
	if errors.Is(err, services.ErrBadInput) {
		response.Fail(c, http.StatusBadRequest, "簽名設定不正確："+errors.Unwrap(err).Error(), nil)
		return
	}
	if err != nil {
		failErr(c, err, "任務群組不存在", "更新任務群組失敗")
		return
	}

	notifyGroupDisabled(c, req.Status, task)
	if req.Sign != nil {
		securityNotify(c, "%s 儲存任務群組「%s」的簽名設定", middleware.CurrentUser(c).UserName, task.Name)
	}
	response.Success(c, task, "任務群組已更新")
}

// UpdateTaskGroupStatusHandler 只切換群組狀態
func (ctrl *TaskController) UpdateTaskGroupStatusHandler(c *gin.Context) {
	var req models.UpdateTaskStatusReq
	if !bindJSON(c, &req) {
		return
	}
	group, err := ctrl.services.TaskServices.UpdateTaskGroupStatus(c.Param("id"), req.Status, middleware.CurrentUser(c).UserName)
	if err != nil {
		failErr(c, err, "任務群組不存在", "更新任務群組失敗")
		return
	}
	notifyGroupDisabled(c, req.Status, group)
	response.Success(c, group, "任務群組狀態已更新")
}

// notifyGroupDisabled 群組存成停用會一起停用底下的任務，等於改了任務；其餘群組修改不影響任務，不通知
func notifyGroupDisabled(c *gin.Context, status string, group *models.TaskGroup) {
	if status == models.STATUS_DISABLED {
		securityNotify(c, "%s 儲存任務群組「%s」為停用（底下的任務一起停用）", middleware.CurrentUser(c).UserName, group.Name)
	}
}

// DeleteTaskGroupHandler 刪除任務群組
func (ctrl *TaskController) DeleteTaskGroupHandler(c *gin.Context) {
	deactivated, err := ctrl.services.TaskServices.DeleteTaskGroup(c.Param("id"), middleware.CurrentUser(c).UserName)
	if err != nil {
		failErr(c, err, "任務群組不存在", "刪除任務群組失敗")
		return
	}

	deactivatedTasks := make([]gin.H, 0, len(deactivated))
	for _, task := range deactivated {
		deactivatedTasks = append(deactivatedTasks, gin.H{"id": task.ID, "name": task.Name})
	}
	securityNotify(c, "%s 刪除了任務群組 #%s（停用了 %d 個任務）", middleware.CurrentUser(c).UserName, c.Param("id"), len(deactivated))
	response.Success(c, gin.H{"deactivated_tasks": deactivatedTasks}, "任務群組已刪除")
}

// CronPreviewHandler 預覽排程的下 5 次執行時間（unix 秒）；格式錯誤回 400，error 為錯誤訊息字串
func (ctrl *TaskController) CronPreviewHandler(c *gin.Context) {
	var req models.CronPreviewReq
	if !bindJSON(c, &req) {
		return
	}
	next, err := scheduler.NextRuns(req.Schedule, time.Now(), 5)
	if err != nil {
		response.Fail(c, http.StatusBadRequest, "排程格式錯誤", err.Error())
		return
	}
	response.Success(c, gin.H{"next": next}, "成功")
}
