package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strconv"
	"strings"
	"time"

	"rovets-trainer/internal/app"
	"rovets-trainer/internal/config"
	"rovets-trainer/internal/web"
)

// firstPort is tried first, so that the address normally stays the same.
const (
	firstPort = 8477
	portTries = 5
)

// openApp shows the app in the browser. The pages are served by a second
// process that keeps running, so every double click ends quickly and simply
// shows the app again.
func openApp(ctx context.Context) error {
	err := start(ctx)
	if err != nil && runtime.GOOS == "darwin" {
		// Without a terminal, an error would otherwise go unseen.
		exec.Command("osascript", "-e", `on run argv
display alert "Rovets Trainer could not start" message (item 1 of argv)
end run`, err.Error()).Run()
	}
	return err
}

func start(ctx context.Context) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	id, err := buildID(self)
	if err != nil {
		return err
	}
	free := 0
	for port := firstPort; port < firstPort+portTries; port++ {
		switch running := ping(port); {
		case running == id:
			return browse(port)
		case running != "":
			// An older version is still running: replace it.
			if err := stopRunning(port); err != nil {
				return err
			}
		}
		if free == 0 && isFree(port) {
			free = port
		}
	}
	if free == 0 {
		return fmt.Errorf("ports %d to %d are all in use by other programs", firstPort, firstPort+portTries-1)
	}
	logPath, err := config.LogPath()
	if err != nil {
		return err
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer logFile.Close()
	cmd := exec.Command(self, "serve", "-port", strconv.Itoa(free))
	cmd.Stdout, cmd.Stderr = logFile, logFile
	detach(cmd)
	if err := cmd.Start(); err != nil {
		return err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	for range 100 {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-exited:
			problem, _ := os.ReadFile(logPath)
			return errors.New(strings.TrimSpace(string(problem)))
		case <-time.After(100 * time.Millisecond):
		}
		if ping(free) == id {
			return browse(free)
		}
	}
	return fmt.Errorf("the app did not start in time, see %s", logPath)
}

// serveCommand is the process that stays running. openApp starts it.
func serveCommand(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", firstPort, "port on this computer")
	if err := fs.Parse(args); err != nil {
		return err
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	id, err := buildID(self)
	if err != nil {
		return err
	}
	a, err := app.Open()
	if err != nil {
		return err
	}
	defer a.Store.Close()
	// Only this computer can connect.
	l, err := net.Listen("tcp", address(*port))
	if err != nil {
		return err
	}
	ctx, quit := context.WithCancel(ctx)
	defer quit()
	log.Printf("open http://%s", address(*port))
	return web.New(a, id, quit).Serve(ctx, l)
}

func address(port int) string { return net.JoinHostPort("127.0.0.1", strconv.Itoa(port)) }

// buildID changes whenever the program file does.
func buildID(path string) (string, error) {
	i, err := os.Stat(path)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(fmt.Appendf(nil, "%s %d %d", path, i.Size(), i.ModTime().UnixNano()))
	return fmt.Sprintf("%x", sum[:6]), nil
}

var local = &http.Client{Timeout: 2 * time.Second}

// ping returns the build that answers on a port, or nothing.
func ping(port int) string {
	res, err := local.Get("http://" + address(port) + "/ping")
	if err != nil {
		return ""
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(io.LimitReader(res.Body, 200))
	id, ok := strings.CutPrefix(string(b), web.PingPrefix)
	if !ok {
		return ""
	}
	return id
}

func stopRunning(port int) error {
	res, err := local.Post("http://"+address(port)+"/quit", "", nil)
	if err != nil {
		return err
	}
	res.Body.Close()
	for range 80 {
		if isFree(port) {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return errors.New("an older version of the app is still running and did not stop")
}

func isFree(port int) bool {
	l, err := net.Listen("tcp", address(port))
	if err != nil {
		return false
	}
	l.Close()
	return true
}

func browse(port int) error {
	url := "http://" + address(port) + "/"
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	fmt.Println("Rovets Trainer is open at", url)
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("could not open your browser, go to %s yourself", url)
	}
	return nil
}
