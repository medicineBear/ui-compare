package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strconv"
	"strings"

	"ui-compare/internal/capture"
	"ui-compare/internal/comparison"
	"ui-compare/internal/edge"
	"ui-compare/internal/fixtures"
)

const liveOptions = " [--cdp-port 端口] [--output 输出目录] [--threshold 0..255]"
const discoverUsage = "用法：UICompare discover (--demo | --config 场景.json)" + liveOptions

type liveFlags struct {
	config, output  string
	demo, portSet   bool
	port, threshold int
}

// Do not echo malformed arguments: they may contain private URLs or paths.
func parseLive(args []string) (liveFlags, error) {
	f := liveFlags{output: "output", threshold: 12}
	invalid := errors.New("请核对参数")
	for len(args) > 0 {
		arg := args[0]
		args = args[1:]
		name, value, inline := strings.Cut(arg, "=")
		switch name {
		case "-h", "--help":
			if inline {
				return f, invalid
			}
			return f, errLiveHelp
		case "--demo":
			if inline {
				return f, invalid
			}
			f.demo = true
			continue
		case "--config", "--output", "--threshold", "--cdp-port":
		default:
			return f, invalid
		}
		if !inline {
			if len(args) == 0 || strings.HasPrefix(args[0], "--") || args[0] == "-h" {
				return f, invalid
			}
			value, args = args[0], args[1:]
		}
		if value == "" {
			return f, invalid
		}
		switch name {
		case "--config":
			f.config = value
		case "--output":
			f.output = value
		default:
			n, err := strconv.Atoi(value)
			if err != nil {
				return f, invalid
			}
			if name == "--threshold" {
				f.threshold = n
			} else {
				f.port = n
				f.portSet = true
			}
		}
	}
	if f.demo == (f.config != "") {
		return f, invalid
	}
	return f, nil
}

var errLiveHelp = errors.New("帮助")

func questions(ctx context.Context, in io.Reader, out io.Writer) edge.Question {
	scanner := bufio.NewScanner(in)
	return func(prompt string) (string, error) {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		fmt.Fprint(out, prompt)
		// os.Stdin can block indefinitely. Ctrl+C must still restore the
		// browser and finalize the manifest before the CLI exits.
		line := make(chan string, 1)
		go func() {
			defer close(line)
			if scanner.Scan() {
				line <- strings.TrimSpace(scanner.Text())
			}
		}()
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case answer, ok := <-line:
			if !ok {
				return "", errors.New("未读取到交互确认，请在终端运行")
			}
			if strings.EqualFold(answer, "q") {
				return "", context.Canceled
			}
			return answer, ctx.Err()
		}
	}
}

type liveBrowser struct {
	manager *edge.Manager
	access  edge.Access
	config  *capture.Config
	close   func()
}

func (f liveFlags) open(ctx context.Context, ask edge.Question) (*liveBrowser, error) {
	if f.demo && f.portSet {
		return nil, errors.New("演示模式不使用 CDP")
	}
	if f.portSet && (f.port < 1 || f.port > 65535) {
		return nil, errors.New("端口无效")
	}
	if f.demo {
		data, err := samples.ReadFile("examples/demo.json")
		if err != nil {
			return nil, errors.New("无法读取内置演示场景")
		}
		cfg, err := capture.ParseConfig(data)
		if err != nil {
			return nil, err
		}
		site, err := fixtures.New(false, false, false)
		if err != nil {
			return nil, err
		}
		cfg.Before, cfg.After, cfg.Allow = site.Before, site.After, site.Allow
		m, a, err := edge.StartDemo(ctx, site, false)
		if err != nil {
			site.Close()
			return nil, err
		}
		return &liveBrowser{m, a, cfg, func() { m.Shutdown(); site.Close() }}, nil
	}
	cfg, err := capture.ReadConfig(f.config)
	if err != nil {
		return nil, err
	}
	m, a, err := edge.StartConfigured(ctx, cfg, f.port, ask)
	if err != nil {
		return nil, err
	}
	return &liveBrowser{m, a, cfg, m.Shutdown}, nil
}

func runLiveCLI(ctx context.Context, args []string, in io.Reader, out, stderr io.Writer) int {
	usage := discoverUsage
	f, err := parseLive(args[1:])
	if err == errLiveHelp {
		fmt.Fprintln(out, usage)
		fmt.Fprintln(out, "只发现区域并生成配置，不截图。--demo 仅使用本机合成页面，不能与 --cdp-port 同用。")
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, usage)
		return 2
	}
	review := false
	r, err := comparison.RunLive(ctx, true, f.output, f.threshold, func(dir string) {
		fmt.Fprintln(out, "任务目录", dir)
	}, func(ctx context.Context, dir string, update func(string, int) error) error {
		if !f.demo {
			fmt.Fprintln(out, "仅发现区域，不截图。仅用于获准的专用 Edge 和已脱敏测试数据。")
		}
		browser, err := f.open(ctx, questions(ctx, in, out))
		if ctx.Err() != nil && err != nil {
			return ctx.Err()
		}
		if err != nil {
			return err
		}
		defer browser.close()
		notify := func(d edge.Discovery) {
			for i, side := range []string{"before", "after"} {
				fmt.Fprintf(out, "%s 发现 %d 个子框架，%d 个滚动区域\n", side, d.Frames[i], d.Regions[i])
			}
			fmt.Fprintf(out, "匹配 %d 对，待确认 %d 项，框架异常 %d 项\n", d.Pairs, d.Pending, d.Issues)
			fmt.Fprintln(out, "区域配置", filepath.Join(dir, "scene.auto.local.json"))
			review = d.Pending > 0 || d.Issues > 0
		}
		return browser.manager.Discover(ctx, browser.access, browser.config, dir, notify)
	})
	if err != nil {
		fmt.Fprintln(stderr, err)
		if r != nil && r.Status == "cancelled" {
			return 130
		}
		return 1
	}
	if review {
		return 2
	}
	return 0
}
