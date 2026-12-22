//go:build windows

package main

import (
	"context"
	"log"

	"github.com/jchv/go-webview2"
)

func runNativeWindow(ctx context.Context, title, url string, width, height int) error {
	w := webview2.NewWithOptions(webview2.WebViewOptions{
		Debug:     false,
		AutoFocus: true,
		WindowOptions: webview2.WindowOptions{
			Title:  title,
			Width:  uint(width),
			Height: uint(height),
			IconId: 2,
			Center: true,
		},
	})
	if w == nil {
		log.Printf("[UI] WebView2 런타임을 열 수 없어 기본 브라우저로 전환합니다: %s", url)
		_ = openBrowserURL(url)
		<-ctx.Done()
		return nil
	}
	defer w.Destroy()

	w.SetSize(width, height, webview2.HintFixed)
	w.Navigate(url)

	go func() {
		<-ctx.Done()
		w.Dispatch(func() {
			w.Terminate()
		})
	}()

	w.Run()
	return nil
}
