package main

import (
	"log"

	"DubMan/app"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	userData, err := mygo.App.Path(mygo.PathUserData)
	if err != nil {
		log.Fatal(err)
	}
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
