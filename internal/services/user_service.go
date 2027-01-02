package services

import (
	"errors"

	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/rs/xid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// ErrLastAdmin 這個動作會讓系統沒有任何啟用中的管理員
var ErrLastAdmin = errors.New("不能移除最後一個啟用中的管理員")

type UserService struct {
	db *gorm.DB
}

func NewUserService(db *gorm.DB) *UserService {
	return &UserService{db: db}
}

// ListUsers 依 name 模糊比對篩選（可留空查全部），limit/offset 分頁
func (s *UserService) ListUsers(name string, limit, offset int) ([]models.User, int64, error) {
	var users []models.User
	query := s.db.Model(&models.User{})
	if name != "" {
		query = query.Where("user_name ILIKE ?", likePattern(name))
	}

	var total int64
	if err := query.Count(&total).Error; err != nil {
		return nil, 0, err
	}

	err := query.Order("created_at, id").Limit(limit).Offset(offset).Find(&users).Error
	return users, total, err
}

func (s *UserService) GetUser(id string) (*models.User, error) {
	var user models.User
	if err := s.db.First(&user, "id = ?", id).Error; err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *UserService) CreateUser(input models.CreateUserReq) (*models.User, error) {
	hashedPassword, err := hashPassword(input.Password)
	if err != nil {
		return nil, err
	}

	status := input.Status
	if status == "" {
		status = models.STATUS_ENABLED
	}

	user := &models.User{
		ID:       xid.New().String(),
		UserName: input.UserName,
		Password: hashedPassword,
		Status:   status,
		IsAdmin:  input.IsAdmin,
	}
	if err := s.db.Create(user).Error; err != nil {
		return nil, err
	}

	return user, nil
}

// UpdateUser Password 為空字串時不更改密碼；改了密碼或停用，就清掉該使用者所有 session
func (s *UserService) UpdateUser(id string, input models.UpdateUserReq) (*models.User, error) {
	var user models.User
	err := s.db.Transaction(func(tx *gorm.DB) error {
		// 鎖住這一列：下面 Save 會寫回整列，不鎖的話會把同時間本人剛改好的密碼蓋回舊的
		if err := tx.Clauses(clause.Locking{Strength: "UPDATE"}).First(&user, "id = ?", id).Error; err != nil {
			return err
		}
		killSessions := false
		if input.Status != "" && input.Status != user.Status {
			user.Status = input.Status
			killSessions = input.Status == models.STATUS_DISABLED
		}
		if input.IsAdmin != nil {
			user.IsAdmin = *input.IsAdmin
		}
		if input.Password != "" {
			hashed, err := hashPassword(input.Password)
			if err != nil {
				return err
			}
			user.Password = hashed
			killSessions = true
		}
		if err := tx.Save(&user).Error; err != nil {
			return err
		}
		if err := ensureActiveAdmin(tx); err != nil {
			return err
		}
		if killSessions {
			return deleteUserSessions(tx, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &user, nil
}

func (s *UserService) UpdateUserStatus(id, status string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Model(&models.User{}).Where("id = ?", id).Update("status", status)
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		if err := ensureActiveAdmin(tx); err != nil {
			return err
		}
		if status == models.STATUS_DISABLED {
			return deleteUserSessions(tx, id)
		}
		return nil
	})
}

// DeleteUser session 由外鍵 OnDelete:CASCADE 一起刪掉
func (s *UserService) DeleteUser(id string) error {
	return s.db.Transaction(func(tx *gorm.DB) error {
		result := tx.Where("id = ?", id).Delete(&models.User{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected == 0 {
			return gorm.ErrRecordNotFound
		}
		return ensureActiveAdmin(tx)
	})
}

// ensureActiveAdmin 在交易裡、變更「之後」檢查還有沒有啟用中的管理員，沒有就回 ErrLastAdmin 讓整筆交易 rollback。
// 先拿交易鎖排隊，兩個管理員同時互相停用時，後到的那筆才看得到前一筆的結果
func ensureActiveAdmin(tx *gorm.DB) error {
	if err := tx.Exec("SELECT pg_advisory_xact_lock(hashtext('schedule-go:last-admin'))").Error; err != nil {
		return err
	}
	var n int64
	if err := tx.Model(&models.User{}).Where("is_admin = ? AND status = ?", true, models.STATUS_ENABLED).Count(&n).Error; err != nil {
		return err
	}
	if n == 0 {
		return ErrLastAdmin
	}
	return nil
}
