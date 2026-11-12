package main

import (
	"context"
	"errors"
	"flag"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"
	"xstudio/internal/localcodex"
)

func main() {
	relay := flag.Bool("relay", false, "Relay stdin/stdout to the local bridge")
	target := flag.String("relay-target", "127.0.0.1:8766", "Loopback bridge target")
	flag.Parse()
	if *relay {
		if err := relayStdio(*target); err != nil {
			log.Fatal(err)
		}
		return
	}
	token := os.Getenv("CODEX_BRIDGE_TOKEN")
	if len(token) < 32 {
		log.Fatal("CODEX_BRIDGE_TOKEN must contain at least 32 characters")
	}
	binary := os.Getenv("CODEX_BINARY")
	if binary == "" {
		binary = "codex"
	}
	home := os.Getenv("CODEX_HOME")
	if home == "" {
		user, _ := os.UserHomeDir()
		home = filepath.Join(user, ".codex")
	}
	model := os.Getenv("LOCAL_CODEX_MODEL")
	if model == "" {
		model = "gpt-6-sol"
	}
	listen := os.Getenv("CODEX_BRIDGE_LISTEN")
	if listen == "" {
		listen = "127.0.0.1:8766"
	}
	bridge := localcodex.New(binary, token, model, home)
	shutdownDone := make(chan struct{})
	var shutdownOnce sync.Once
	server := &http.Server{Addr: listen, Handler: bridge, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 11 * time.Minute, MaxHeaderBytes: 8192}
	bridge.Shutdown = func() {
		shutdownOnce.Do(func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			_ = server.Shutdown(ctx)
			close(shutdownDone)
		})
	}
	log.Printf("local Codex bridge listening on %s", listen)
	if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		log.Fatal(err)
	}
	<-shutdownDone
}

func relayStdio(target string) error {
	host, _, err := net.SplitHostPort(target)
	if err != nil || net.ParseIP(host) == nil || !net.ParseIP(host).IsLoopback() {
		return errors.New("relay target must be a loopback address")
	}
	conn, err := net.DialTimeout("tcp", target, 5*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()
	go func() {
		_, _ = io.Copy(conn, os.Stdin)
		if tcp, ok := conn.(*net.TCPConn); ok {
			_ = tcp.CloseWrite()
		}
	}()
	_, err = io.Copy(os.Stdout, conn)
	return err
}
