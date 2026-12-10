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
			Title:     "配音侠",
			Width:     1240,
			Height:    800,
			MinWidth:  1020,
			MinHeight: 640,
			Content:   ui.View(a.View),
		})
	})
	if err := mygo.App.Run(); err != nil {
		_ = a.Close()
		log.Fatal(err)
	}
}
