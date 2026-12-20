package controllers

import (
	"errors"
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/q90016200/scheduler-go/internal/app"
	"github.com/q90016200/scheduler-go/internal/middleware"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/services"
	"github.com/q90016200/scheduler-go/pkg/response"
	"golang.org/x/crypto/bcrypt"
	"gorm.io/gorm"
)

// failUserErr 使用者管理共用的錯誤對應：違反管理員規則 409、密碼過長 400、找不到 404、其餘 500
func failUserErr(c *gin.Context, err error, internalMsg string) {
	switch {
	case errors.Is(err, services.ErrLastAdmin):
		response.Fail(c, http.StatusConflict, err.Error(), nil)
	case errors.Is(err, bcrypt.ErrPasswordTooLong):
		response.Fail(c, http.StatusBadRequest, "密碼不能超過 72 bytes", nil)
	case errors.Is(err, gorm.ErrDuplicatedKey):
		response.Fail(c, http.StatusConflict, "使用者名稱已存在", nil)
	default:
		failErr(c, err, "使用者不存在", internalMsg)
	}
}

// isSelf 管理員不能透過使用者管理停用/刪除自己，也不能在這裡改自己的密碼（要走需要舊密碼的 /auth/password）
func isSelf(c *gin.Context) bool {
	u := middleware.CurrentUser(c)
	return u != nil && u.ID == c.Param("id")
}

type UserController struct {
	services *app.AppServices
}

func NewUserController(services *app.AppServices) *UserController {
	return &UserController{services: services}
}

// ListUsersHandler 列出使用者，可用 name 模糊篩選，limit/offset 分頁
func (ctrl *UserController) ListUsersHandler(c *gin.Context) {
	name := c.Query("name")

	limit, offset := pageParams(c)

	users, total, err := ctrl.services.UserService.ListUsers(name, limit, offset)
	if err != nil {
		failErr(c, err, "", "取得使用者清單失敗")
		return
	}

	response.Success(c, gin.H{"users": users, "total": total, "limit": limit, "offset": offset}, "成功獲取使用者清單")
}

// GetUserHandler 取得單一使用者
func (ctrl *UserController) GetUserHandler(c *gin.Context) {
	user, err := ctrl.services.UserService.GetUser(c.Param("id"))
	if err != nil {
		failErr(c, err, "使用者不存在", "取得使用者失敗")
		return
	}

	response.Success(c, user, "成功獲取使用者")
}

// CreateUserHandler 建立使用者
func (ctrl *UserController) CreateUserHandler(c *gin.Context) {

	var req models.CreateUserReq
	if !bindJSON(c, &req) {
		return
	}

	user, err := ctrl.services.UserService.CreateUser(req)
	if err != nil {
		failUserErr(c, err, "建立使用者失敗")
		return
	}
	securityNotify(c, "%s 建立了帳號 %s%s", middleware.CurrentUser(c).UserName, user.UserName, adminTag(user.IsAdmin))

	response.Success(c, user, "使用者已建立")
}

// UpdateUserHandler 更新使用者
func (ctrl *UserController) UpdateUserHandler(c *gin.Context) {

	var req models.UpdateUserReq
	if !bindJSON(c, &req) {
		return
	}
	if isSelf(c) && (req.Password != "" || req.Status == models.STATUS_DISABLED) {
		response.Fail(c, http.StatusBadRequest, "不能在這裡停用自己或變更自己的密碼，請到「帳號設定」", nil)
		return
	}

	// 先讀舊值，才知道這次是不是「新給」管理員權限（讀取與更新之間的競爭只影響通知，可接受）
	before, err := ctrl.services.UserService.GetUser(c.Param("id"))
	if err != nil {
		failErr(c, err, "使用者不存在", "更新使用者失敗")
		return
	}
	user, err := ctrl.services.UserService.UpdateUser(c.Param("id"), req)
	if err != nil {
		failUserErr(c, err, "更新使用者失敗")
		return
	}
	actor := middleware.CurrentUser(c).UserName
	if !before.IsAdmin && user.IsAdmin {
		securityNotify(c, "%s 給了 %s 管理員權限", actor, user.UserName)
	}
	if req.Password != "" {
		securityNotify(c, "%s 重設了 %s 的密碼", actor, user.UserName)
	}

	response.Success(c, user, "使用者已更新")
}

// UpdateUserStatusHandler 切換使用者啟用/停用狀態
func (ctrl *UserController) UpdateUserStatusHandler(c *gin.Context) {

	var req models.UpdateUserStatusReq
	if !bindJSON(c, &req) {
		return
	}

	if isSelf(c) && req.Status == models.STATUS_DISABLED {
		response.Fail(c, http.StatusBadRequest, "不能停用自己", nil)
		return
	}
	if err := ctrl.services.UserService.UpdateUserStatus(c.Param("id"), req.Status); err != nil {
		failUserErr(c, err, "更新使用者狀態失敗")
		return
	}

	response.Success(c, gin.H{}, "使用者狀態已更新")
}

// DeleteUserHandler 刪除使用者
func (ctrl *UserController) DeleteUserHandler(c *gin.Context) {
	if isSelf(c) {
		response.Fail(c, http.StatusBadRequest, "不能刪除自己", nil)
		return
	}
	if err := ctrl.services.UserService.DeleteUser(c.Param("id")); err != nil {
		failUserErr(c, err, "刪除使用者失敗")
		return
	}

	response.Success(c, gin.H{}, "使用者已刪除")
}

// ResetMFAHandler 使用者手機掉了、備用碼也沒了：清掉他的 2FA 與所有 session，下次登入要重新綁定。
// 不能重設自己的（自己要換手機走「帳號設定 → 重新綁定」，需要密碼 + 驗證碼）
// CreateInviteHandler 建立邀請連結。回傳 token，前端組成 <網站>/invite#token=...（放 # 後面，不會出現在伺服器或代理的 log）
func (ctrl *UserController) CreateInviteHandler(c *gin.Context) {
	var req models.CreateInviteReq
	if !bindJSON(c, &req) {
		return
	}
	token, inv, err := ctrl.services.UserService.CreateInvite(req, middleware.CurrentUser(c).UserName)
	if err != nil {
		failUserErr(c, err, "建立邀請失敗")
		return
	}
	response.Success(c, gin.H{"token": token, "user_name": inv.UserName, "expires_at": inv.ExpiresAt}, "已建立邀請")
}

// ListInvitesHandler 列出未過期的邀請。不回傳 token 或其 hash；id 就是帳號名稱（DELETE 用）
func (ctrl *UserController) ListInvitesHandler(c *gin.Context) {
	invs, err := ctrl.services.UserService.ListInvites()
	if err != nil {
		failInternal(c, err, "取得邀請列表失敗")
		return
	}
	out := make([]gin.H, 0, len(invs))
	for _, inv := range invs {
		out = append(out, gin.H{"id": inv.UserName, "name": inv.UserName, "is_admin": inv.IsAdmin,
			"expires_at": inv.ExpiresAt, "created_by": inv.CreatedBy, "created_at": inv.CreatedAt})
	}
	response.Success(c, out, "成功")
}

// DeleteInviteHandler 撤銷邀請（id = 帳號名稱）
func (ctrl *UserController) DeleteInviteHandler(c *gin.Context) {
	if err := ctrl.services.UserService.DeleteInvite(c.Param("id")); err != nil {
		failErr(c, err, "找不到這個邀請", "撤銷邀請失敗")
		return
	}
	response.Success(c, gin.H{}, "已撤銷邀請")
}

func (ctrl *UserController) ResetMFAHandler(c *gin.Context) {
	if isSelf(c) {
		response.Fail(c, http.StatusBadRequest, "不能重設自己的兩步驟驗證，請到「帳號設定」重新綁定", nil)
		return
	}
	target, err := ctrl.services.UserService.GetUser(c.Param("id"))
	if err != nil {
		failErr(c, err, "使用者不存在", "重設兩步驟驗證失敗")
		return
	}
	if err := ctrl.services.MFAService.Reset(c.Param("id")); err != nil {
		failInternal(c, err, "重設兩步驟驗證失敗")
		return
	}
	securityNotify(c, "%s 重設了 %s 的兩步驟驗證（含 passkey、備用碼）", middleware.CurrentUser(c).UserName, target.UserName)
	response.Success(c, gin.H{}, "已重設，該使用者下次登入時要重新綁定")
}

func adminTag(isAdmin bool) string {
	if isAdmin {
		return "（管理員）"
	}
	return ""
}
