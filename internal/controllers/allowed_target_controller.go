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
	"gorm.io/gorm"
)

// AllowedTargetController 排程任務的允許目標清單：所有登入者可看（建任務時要知道能填什麼），只有管理員能改
type AllowedTargetController struct {
	services *app.AppServices
}

func NewAllowedTargetController(services *app.AppServices) *AllowedTargetController {
	return &AllowedTargetController{services: services}
}

func (ctrl *AllowedTargetController) ListHandler(c *gin.Context) {
	rows, err := ctrl.services.AllowedTargetService.List()
	if err != nil {
		failInternal(c, err, "取得允許目標失敗")
		return
	}
	response.Success(c, rows, "成功")
}

func (ctrl *AllowedTargetController) CreateHandler(c *gin.Context) {
	var req models.CreateAllowedTargetReq
	if !bindJSON(c, &req) {
		return
	}
	row, err := ctrl.services.AllowedTargetService.Create(req, middleware.CurrentUser(c).UserName)
	switch {
	case errors.Is(err, services.ErrInvalidPattern):
		response.Fail(c, http.StatusBadRequest, err.Error(), nil)
	case errors.Is(err, gorm.ErrDuplicatedKey):
		response.Fail(c, http.StatusConflict, "這個目標已經在清單上", nil)
	case err != nil:
		failInternal(c, err, "新增允許目標失敗")
	default:
		response.Success(c, row, "已新增")
	}
}

func (ctrl *AllowedTargetController) DeleteHandler(c *gin.Context) {
	if err := ctrl.services.AllowedTargetService.Delete(c.Param("id")); err != nil {
		failErr(c, err, "找不到這個目標", "刪除允許目標失敗")
		return
	}
	response.Success(c, gin.H{}, "已刪除")
}
