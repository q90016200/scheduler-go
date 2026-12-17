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

	user, err := ctrl.services.UserService.UpdateUser(c.Param("id"), req)
	if err != nil {
		failUserErr(c, err, "更新使用者失敗")
		return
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
