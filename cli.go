package main

import (
	"context"
	"flag"
	"fmt"
	"io"
	"os"

	"ui-compare/internal/comparison"
)

func runCLI(ctx context.Context, args []string, out io.Writer) int {
	const usage = "用法：UICompare demo [--missing] | images 旧版.png 新版.png | replay 原任务目录  [--output 输出目录] [--threshold 0..255] | pdf 旧版.pdf 新版.pdf [--output 输出目录] [--dpi 144] [--threshold 12]" + demoUsage + "\n  desktop [--self-test]"
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Fprintln(out, usage)
		fmt.Fprintln(out, discoverUsage)
		fmt.Fprintln(out, captureUsage)
		return 0
	}
	if args[0] == "browser-demo" || args[0] == "complex-demo" {
		return runBrowserDemo(ctx, args, out)
	}
	if args[0] == "pdf" {
		return runPDF(ctx, args[1:], out)
	}
	if args[0] == "discover" || args[0] == "capture" {
		return runLiveCLI(ctx, args, os.Stdin, out, os.Stderr)
	}
	if len(args) == 2 && args[0] == "desktop" && args[1] == "--self-test" || len(args) == 1 && args[0] == "--self-test" {
		return desktopSelfTest(ctx, out)
	}
	o := comparison.Options{Mode: args[0]}
	args = args[1:]
	f := flag.NewFlagSet("UICompare", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	f.StringVar(&o.Output, "output", "output", "")
	f.IntVar(&o.Threshold, "threshold", 12, "")
	switch o.Mode {
	case "images":
		if len(args) < 2 {
			fmt.Fprintln(out, usage)
			return 1
		}
		o.Before, o.After, args = args[0], args[1], args[2:]
	case "replay":
		if len(args) < 1 {
			fmt.Fprintln(out, usage)
			return 1
		}
		o.Source, args = args[0], args[1:]
	case "demo":
		f.BoolVar(&o.Missing, "missing", false, "")
	default:
		fmt.Fprintln(out, usage)
		return 1
	}
	if f.Parse(args) != nil || f.NArg() != 0 {
		fmt.Fprintln(out, usage)
		return 1
	}
	r, err := comparison.Run(ctx, o, nil)
	if r != nil {
		fmt.Fprintln(out, r.Status, r.Verdict, r.Dir)
	}
	if err != nil {
		fmt.Fprintln(out, err)
		if r != nil && r.Status == "cancelled" {
			return 130
		}
		return 1
	}
	if r.ComparisonStatus != "complete" {
		return 2
	}
	return 0
}
