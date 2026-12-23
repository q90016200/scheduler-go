package models

import (
	"strings"
	"testing"

	"github.com/q90016200/scheduler-go/pkg/utils"
)

// 名稱長度上限要跟 DB 欄位一致，且以字元（不是 byte）計
func TestNameLengthValidation(t *testing.T) {
	for _, n := range []int{100, 101} {
		err := utils.MyValidator.Struct(CreateTaskReq{Name: strings.Repeat("字", n), Schedule: "* * * * *", Type: "http", EndPoint: "http://a", Method: "GET"})
		if (err != nil) != (n > 100) {
			t.Errorf("task name %d chars: err = %v", n, err)
		}
	}
	for _, n := range []int{50, 51} {
		err := utils.MyValidator.Struct(CreateTaskGroupReq{Name: strings.Repeat("字", n)})
		if (err != nil) != (n > 50) {
			t.Errorf("group name %d chars: err = %v", n, err)
		}
	}
}
