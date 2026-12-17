// admin 伺服器端管理工具：直接連 DB，不經過 HTTP，所以 IP 白名單、登入都擋不到它（用來建第一個管理員、救援）。
//
//	./admin create [--admin] <user_name>   建立使用者，密碼從終端機輸入（不會留在指令紀錄）
//	./admin invite [--admin] <user_name>   產生 24 小時有效的邀請連結，對方自己設密碼、綁 2FA
//	./admin reset-mfa <user_name>          清掉該使用者的兩步驟驗證與所有登入，下次登入要重新綁定（手機掉了的救援）
package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/q90016200/scheduler-go/config"
	"github.com/q90016200/scheduler-go/internal/database"
	"github.com/q90016200/scheduler-go/internal/models"
	"github.com/q90016200/scheduler-go/internal/services"
	"github.com/q90016200/scheduler-go/pkg/utils"
	"golang.org/x/term"
	"gorm.io/gorm"
)

func usage() {
	fmt.Fprintln(os.Stderr, "用法：\n  admin create [--admin] <user_name>\n  admin invite [--admin] <user_name>\n  admin reset-mfa <user_name>")
	os.Exit(2)
}

func main() {
	if len(os.Args) < 2 {
		usage()
	}
	var err error
	switch os.Args[1] {
	case "create":
		err = create(os.Args[2:])
	case "invite":
		err = invite(os.Args[2:])
	case "reset-mfa":
		err = resetMFA(os.Args[2:])
	default:
		usage()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "錯誤：", err)
		os.Exit(1)
	}
}

func create(args []string) error {
	fs := flag.NewFlagSet("create", flag.ExitOnError)
	isAdmin := fs.Bool("admin", false, "設為管理員")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}

	password, err := readPassword()
	if err != nil {
		return err
	}
	req := models.CreateUserReq{UserName: fs.Arg(0), Password: password, IsAdmin: *isAdmin}
	// 跟 API 用同一套驗證規則（密碼長度等）
	if err := utils.MyValidator.Struct(req); err != nil {
		return fmt.Errorf("輸入不合法（使用者名稱最多 20 字，密碼 10-72 字）：%w", err)
	}

	db, err := openDB()
	if err != nil {
		return err
	}
	user, err := services.NewUserService(db).CreateUser(req)
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return fmt.Errorf("使用者名稱 %q 已存在", req.UserName)
	}
	if err != nil {
		return err
	}
	fmt.Printf("已建立使用者 %s（id=%s，管理員=%v）\n", user.UserName, user.ID, user.IsAdmin)
	return nil
}

func invite(args []string) error {
	fs := flag.NewFlagSet("invite", flag.ExitOnError)
	isAdmin := fs.Bool("admin", false, "設為管理員")
	_ = fs.Parse(args)
	if fs.NArg() != 1 {
		usage()
	}
	req := models.CreateInviteReq{UserName: fs.Arg(0), IsAdmin: *isAdmin}
	if err := utils.MyValidator.Struct(req); err != nil {
		return fmt.Errorf("使用者名稱最多 20 字：%w", err)
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	token, _, err := services.NewUserService(db).CreateInvite(req, "cli")
	if errors.Is(err, gorm.ErrDuplicatedKey) {
		return fmt.Errorf("使用者名稱 %q 已存在", req.UserName)
	}
	if err != nil {
		return err
	}
	fmt.Printf("邀請連結（%s，24 小時內有效、只能用一次；前面接上網站網址）：\n/invite#token=%s\n", req.UserName, token)
	return nil
}

func resetMFA(args []string) error {
	if len(args) != 1 {
		usage()
	}
	db, err := openDB()
	if err != nil {
		return err
	}
	var user models.User
	if err := db.First(&user, "user_name = ?", args[0]).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return fmt.Errorf("找不到使用者 %q", args[0])
		}
		return err
	}
	if err := services.NewMFAService(db).Reset(user.ID); err != nil {
		return err
	}
	fmt.Printf("已重設 %s 的兩步驟驗證，下次登入時要重新綁定\n", user.UserName)
	return nil
}

func openDB() (*gorm.DB, error) {
	config.LoadConfig()
	return database.InitializeDB()
}

// readPassword 終端機輸入時不回顯、要輸入兩次；從管線輸入時（非終端機）讀一行，方便自動化
func readPassword() (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		var p string
		_, err := fmt.Fscanln(os.Stdin, &p)
		return p, err
	}
	fmt.Fprint(os.Stderr, "密碼：")
	p1, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	fmt.Fprint(os.Stderr, "再輸入一次：")
	p2, err := term.ReadPassword(fd)
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return "", err
	}
	if string(p1) != string(p2) {
		return "", errors.New("兩次輸入的密碼不一樣")
	}
	return string(p1), nil
}
