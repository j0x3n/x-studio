package creative

import (
	"context"
	"fmt"
	"os"
	"sync"
	"time"

	"github.com/chromedp/chromedp"
)

type detailBrowser struct {
	mu          sync.Mutex
	once        sync.Once
	path        string
	ctx         context.Context
	cancel      context.CancelFunc
	allocCancel context.CancelFunc
	idle        *time.Timer
	generation  uint64
}

func (browser *detailBrowser) closeLocked() {
	if browser.idle != nil {
		browser.idle.Stop()
		browser.idle = nil
	}
	if browser.cancel != nil {
		browser.cancel()
		browser.allocCancel()
	}
	browser.ctx, browser.cancel, browser.allocCancel = nil, nil, nil
}

func (browser *detailBrowser) close() {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	browser.closeLocked()
}

func (browser *detailBrowser) release() {
	browser.mu.Lock()
	defer browser.mu.Unlock()
	if browser.idle != nil {
		browser.idle.Stop()
	}
	browser.generation++
	generation := browser.generation
	browser.idle = time.AfterFunc(15*time.Second, func() {
		browser.mu.Lock()
		defer browser.mu.Unlock()
		if browser.generation == generation {
			browser.closeLocked()
		}
	})
}

func (a *Module) startDetailBrowser() (context.Context, error) {
	browser := &a.detailBrowser
	browser.mu.Lock()
	defer browser.mu.Unlock()
	browser.once.Do(func() { a.OnClose(browser.close) })
	browser.generation++ // 使已经触发、正等待锁的旧空闲回调失效。
	path := detailChromePath(a.Cfg.ChromePath)
	if browser.idle != nil {
		browser.idle.Stop()
		browser.idle = nil
	}
	if browser.ctx != nil && (browser.ctx.Err() != nil || browser.path != path) {
		browser.closeLocked()
	}
	if browser.ctx != nil {
		return browser.ctx, nil
	}
	if path == "" {
		return nil, fmt.Errorf("详情排版需要 Chromium，请设置 CHROME_PATH")
	}
	opts := append(chromedp.DefaultExecAllocatorOptions[:], chromedp.ExecPath(path), chromedp.Flag("disable-dev-shm-usage", true), chromedp.Flag("hide-scrollbars", true), chromedp.Flag("force-color-profile", "srgb"))
	if os.Getenv("CHROME_NO_SANDBOX") == "1" {
		opts = append(opts, chromedp.NoSandbox)
	}
	alloc, closeAlloc := chromedp.NewExecAllocator(context.Background(), opts...)
	root, cancel := chromedp.NewContext(alloc)
	timer := time.AfterFunc(30*time.Second, cancel)
	if err := chromedp.Run(root); err != nil {
		timer.Stop()
		cancel()
		closeAlloc()
		return nil, fmt.Errorf("详情排版引擎启动失败：%w", err)
	}
	timer.Stop()
	browser.ctx, browser.cancel, browser.allocCancel, browser.path = root, cancel, closeAlloc, path
	return root, nil
}
