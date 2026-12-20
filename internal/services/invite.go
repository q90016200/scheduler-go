package services

import (
	"errors"
	"time"

	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/rs/xid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// InviteTTL 邀請連結有效時間
const InviteTTL = 24 * time.Hour

// ErrInviteInvalid 邀請不存在、已用過或已過期（三者不區分，不給猜的人線索）
var ErrInviteInvalid = errors.New("邀請連結無效或已過期")

// CreateInvite 建立邀請，回傳要放進連結的原始 token（DB 只存 hash）。
// 同一個名稱再邀請一次，舊的連結就失效（發錯人時的撤回方式）
func (s *UserService) CreateInvite(input models.CreateInviteReq, createdBy string) (string, *models.UserInvite, error) {
	token, err := newToken()
	if err != nil {
		return "", nil, err
	}
	inv := &models.UserInvite{
		ID:        hashToken(token),
		UserName:  input.UserName,
		IsAdmin:   input.IsAdmin,
		CreatedBy: createdBy,
		ExpiresAt: time.Now().Add(InviteTTL).Unix(),
	}
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var n int64
		if err := tx.Model(&models.User{}).Where("user_name = ?", input.UserName).Count(&n).Error; err != nil {
			return err
		}
		if n > 0 {
			return gorm.ErrDuplicatedKey
		}
		if err := tx.Where("user_name = ?", input.UserName).Delete(&models.UserInvite{}).Error; err != nil {
			return err
		}
		return tx.Create(inv).Error
	})
	if err != nil {
		return "", nil, err
	}
	return token, inv, nil
}

// PeekInvite 給邀請頁顯示帳號名稱用，不消耗邀請
func (s *UserService) PeekInvite(token string) (*models.UserInvite, error) {
	var inv models.UserInvite
	err := s.db.First(&inv, "id = ? AND expires_at > ?", hashToken(token), time.Now().Unix()).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return nil, ErrInviteInvalid
	}
	return &inv, err
}

// AcceptInvite 用邀請建立帳號。刪除邀請（DELETE ... RETURNING）與建立使用者在同一個交易：
// 兩個人同時用同一條連結只有一個會成功；建立失敗（名稱被搶走）邀請會留著
func (s *UserService) AcceptInvite(token, password string) (*models.User, error) {
	hashed, err := hashPassword(password)
	if err != nil {
		return nil, err
	}
	var user models.User
	err = s.db.Transaction(func(tx *gorm.DB) error {
		var inv models.UserInvite
		res := tx.Clauses(clause.Returning{}).Where("id = ? AND expires_at > ?", hashToken(token), time.Now().Unix()).Delete(&inv)
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected == 0 {
			return ErrInviteInvalid
		}
		user = models.User{
			ID:       xid.New().String(),
			UserName: inv.UserName,
			Password: hashed,
			Status:   models.STATUS_ENABLED,
			IsAdmin:  inv.IsAdmin,
		}
		return tx.Create(&user).Error
	})
	if err != nil {
		return nil, err
	}
	return &user, nil
}

// ListInvites 尚未過期的邀請，舊到新
func (s *UserService) ListInvites() ([]models.UserInvite, error) {
	var invs []models.UserInvite
	err := s.db.Where("expires_at > ?", time.Now().Unix()).Order("created_at, user_name").Find(&invs).Error
	return invs, err
}

// DeleteInvite 撤銷邀請。邀請的主鍵是 token 的 hash（不能外流），所以對外以帳號名稱當 id（同名只會有一筆）
func (s *UserService) DeleteInvite(userName string) error {
	res := s.db.Where("user_name = ?", userName).Delete(&models.UserInvite{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}
