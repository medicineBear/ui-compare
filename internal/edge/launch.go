package edge

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"
)

var errLaunch = errors.New("无法启动专用 Edge，请检查是否已安装 Edge、专用目录是否被占用，以及企业调试策略")

func executable() string {
	var paths []string
	switch runtime.GOOS {
	case "windows":
		for _, v := range []string{"ProgramFiles(x86)", "ProgramFiles", "LOCALAPPDATA"} {
			if root := os.Getenv(v); filepath.IsAbs(root) {
				paths = append(paths, filepath.Join(root, "Microsoft", "Edge", "Application", "msedge.exe"))
			}
		}
	case "darwin":
		const app = "Microsoft Edge.app/Contents/MacOS/Microsoft Edge"
		paths = append(paths, filepath.Join("/Applications", app))
		if home, err := os.UserHomeDir(); err == nil {
			paths = append(paths, filepath.Join(home, "Applications", app))
		}
	default:
		for _, cmd := range []string{"microsoft-edge-stable", "microsoft-edge"} {
			if path, err := exec.LookPath(cmd); err == nil {
				paths = append(paths, path)
			}
		}
	}
	for _, path := range paths {
		if st, err := os.Stat(path); err == nil && st.Mode().IsRegular() {
			return path
		}
	}
	return ""
}

func launch(ctx context.Context) (*protocol, error) {
	root, err := os.UserConfigDir()
	if runtime.GOOS == "windows" {
		root, err = os.UserCacheDir()
	}
	if err != nil || !filepath.IsAbs(root) {
		return nil, errLaunch
	}
	return launchProfile(ctx, filepath.Join(root, "UICompare", "GoEdgeProfile"), false)
}

func activePort(file string) (int, string) {
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() || info.Size() > 1024 {
		return 0, ""
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return 0, ""
	}
	lines := strings.Fields(string(b))
	if len(lines) != 2 || !browserPath.MatchString(lines[1]) {
		return 0, ""
	}
	port, err := strconv.Atoi(lines[0])
	if err != nil || port < 1 || port > 65535 {
		return 0, ""
	}
	return port, lines[1]
}

func launchProfile(ctx context.Context, profile string, headless bool, extraFlags ...string) (*protocol, error) {
	exe := executable()
	if exe == "" || os.MkdirAll(profile, 0700) != nil {
		return nil, errLaunch
	}
	if st, err := os.Lstat(profile); err != nil || !st.IsDir() {
		return nil, errLaunch
	}
	file := filepath.Join(profile, "DevToolsActivePort")
	_, previous := activePort(file)
	args := []string{"--user-data-dir=" + profile, "--remote-debugging-address=127.0.0.1", "--remote-debugging-port=0", "--no-first-run", "--no-default-browser-check"}
	args = append(args, extraFlags...)
	if headless {
		args = append(args, "--headless=new", "--disable-background-networking")
	}
	cmd := exec.Command(exe, append(args, "about:blank")...)
	// Do not inherit browser output: it may include the debugging endpoint.
	if err := cmd.Start(); err != nil {
		return nil, errLaunch
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			// Only the process we started, and only before a session is established.
			_ = cmd.Process.Kill()
			select {
			case <-done:
			case <-time.After(time.Second):
			}
			return nil, errLaunch
		case <-done:
			return nil, errLaunch
		case <-ticker.C:
			port, path := activePort(file)
			if port == 0 || path == previous {
				continue
			}
			if p, err := connect(ctx, port, path); err == nil {
				select {
				case <-done:
					p.close()
					return nil, errLaunch
				default:
					p.exited = done
					p.process, p.port, p.path = cmd.Process, port, path
					return p, nil
				}
			}
		}
	}
}
