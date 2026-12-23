package controllers

import (
	"context"
	"errors"
	"net/http"
	"time"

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
	rows, blocked, err := ctrl.services.AllowedTargetService.List()
	if err != nil {
		failInternal(c, err, "取得允許目標失敗")
		return
	}
	response.Success(c, gin.H{"targets": rows, "blocked_tasks": blocked}, "成功")
}

// CheckHandler 即時檢查 endpoint 是否在允許清單上，任何登入者可用
func (ctrl *AllowedTargetController) CheckHandler(c *gin.Context) {
	var req models.CheckTargetReq
	if !bindJSON(c, &req) {
		return
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), 3*time.Second)
	defer cancel()
	allowed, reason := ctrl.services.AllowedTargetService.Check(ctx, req.Type, req.Endpoint)
	response.Success(c, gin.H{"allowed": allowed, "error": reason}, "成功")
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
		securityNotify(c, "%s 新增了允許目標 %s", middleware.CurrentUser(c).UserName, row.Pattern)
		response.Success(c, row, "已新增")
	}
}

func (ctrl *AllowedTargetController) DeleteHandler(c *gin.Context) {
	row, err := ctrl.services.AllowedTargetService.Delete(c.Param("id"))
	if err != nil {
		failErr(c, err, "找不到這個目標", "刪除允許目標失敗")
		return
	}
	securityNotify(c, "%s 刪除了允許目標 %s", middleware.CurrentUser(c).UserName, row.Pattern)
	response.Success(c, gin.H{}, "已刪除")
}
