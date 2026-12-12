package main

import (
	"log"
	"os"
	"path/filepath"

	"DubMan/app"
	"DubMan/internal/platform"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	// 绿色软件：所有数据（数据库、模型、样本、生成的文件）都放在
	// 程序所在目录的 data 下，并按类分子目录；mygo 自己的文件
	//（语言、恢复文档）放 data/app，日志与缓存单独成目录。
	userData := platform.DataDir()
	if err := mkDir(userData); err != nil {
		log.Fatal(err)
	}
	// 把旧位置（开发 app 包里的 data、系统用户目录）的数据搬过来；
	// 搬不动的（权限、文件占用）记进日志，原文件保留可重试。
	if warnings := platform.MigrateLegacyData(userData); len(warnings) > 0 {
		for _, w := range warnings {
			log.Printf("[数据迁移] %s", w)
		}
	}
	mygo.App.SetPath(mygo.PathUserData, filepath.Join(userData, "app"))
	mygo.App.SetPath(mygo.PathLogs, filepath.Join(userData, "logs"))
	mygo.App.SetPath(mygo.PathCache, filepath.Join(userData, "cache"))

	a, err := app.New(userData)
	if err != nil {
		log.Fatal(err)
	}
	defer a.Close()
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title: "配音侠",
			// 隐藏系统标题栏，窗口内容铺满整窗；红绿灯浮在 96px 浅灰导航栏上方。
			// X 让三个按钮在导航栏里水平居中（按钮组约 52px），Y 决定标题带高度。
			TitleBarStyle:        mygo.TitleBarHiddenInset,
			TrafficLightPosition: &mygo.Point{X: 22, Y: 16},
			BackgroundColor:      "light-dark(#F5F6F7, #131415)",
			Width:                1240,
			Height:               800,
			MinWidth:             1020,
			MinHeight:            640,
			Content:              ui.View(a.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		_ = a.Close()
		log.Fatal(err)
	}
}

// mkDir 创建数据目录（os.MkdirAll 的错误包装，保持 main 简短）。
func mkDir(dir string) error {
	return os.MkdirAll(dir, 0o700)
}
