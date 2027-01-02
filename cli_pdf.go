package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"ui-compare/internal/comparison"
	"ui-compare/internal/pdfrender"
)

const pdfUsage = "用法：UICompare pdf 旧版.pdf 新版.pdf [--output 输出目录] [--dpi 144] [--threshold 12]"

// runPDF renders two PDFs with the shared embedded PDFium renderer and runs
// the existing offline comparison pipeline. It follows the existing CLI exit
// codes: 0 complete, 2 partial/review, 1 failure, 130 cancelled. Passwords are
// intentionally not accepted on the command line.
func runPDF(ctx context.Context, args []string, out io.Writer) int {
	for _, a := range args {
		if a == "-h" || a == "--help" {
			fmt.Fprintln(out, pdfUsage)
			return 0
		}
	}
	before, after, output, dpi, threshold, err := parsePDFArgs(args)
	if err != nil {
		fmt.Fprintln(out, pdfUsage)
		return 1
	}
	r, err := comparison.Run(ctx, comparison.Options{
		Mode: "pdf", Before: before, After: after,
		Output: output, Threshold: threshold, DPI: dpi,
	}, nil)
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

// parsePDFArgs accepts flags before or after the two positional PDF paths,
// matching the prototype pdf-render behavior and the existing images command
// convention where positionals are followed by flags.
func parsePDFArgs(args []string) (before, after, output string, dpi, threshold int, err error) {
	output = "output"
	dpi = pdfrender.DefaultDPI
	threshold = 12
	var positional []string
	usageErr := fmt.Errorf("invalid arguments")
	value := func(i *int) (string, bool) {
		if *i+1 >= len(args) {
			return "", false
		}
		*i++
		return args[*i], true
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--output" || a == "-output":
			v, ok := value(&i)
			if !ok {
				return "", "", "", 0, 0, usageErr
			}
			output = v
		case strings.HasPrefix(a, "--output="):
			output = strings.TrimPrefix(a, "--output=")
		case a == "--dpi" || a == "-dpi":
			v, ok := value(&i)
			if !ok {
				return "", "", "", 0, 0, usageErr
			}
			dpi, err = strconv.Atoi(v)
			if err != nil {
				return "", "", "", 0, 0, usageErr
			}
		case strings.HasPrefix(a, "--dpi="):
			dpi, err = strconv.Atoi(strings.TrimPrefix(a, "--dpi="))
			if err != nil {
				return "", "", "", 0, 0, usageErr
			}
		case a == "--threshold" || a == "-threshold":
			v, ok := value(&i)
			if !ok {
				return "", "", "", 0, 0, usageErr
			}
			threshold, err = strconv.Atoi(v)
			if err != nil {
				return "", "", "", 0, 0, usageErr
			}
		case strings.HasPrefix(a, "--threshold="):
			threshold, err = strconv.Atoi(strings.TrimPrefix(a, "--threshold="))
			if err != nil {
				return "", "", "", 0, 0, usageErr
			}
		case strings.HasPrefix(a, "-"):
			return "", "", "", 0, 0, usageErr
		default:
			positional = append(positional, a)
		}
	}
	if len(positional) != 2 || output == "" || dpi < 1 || dpi > 600 || threshold < 0 || threshold > 255 {
		return "", "", "", 0, 0, usageErr
	}
	return positional[0], positional[1], output, dpi, threshold, nil
}
