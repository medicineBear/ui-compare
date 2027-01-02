package main

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"ui-compare/internal/pdfrender"
)

const pdfRenderUsage = "用法：UICompare pdf-render 输入.pdf [--output 输出目录] [--dpi 144]"

// runPDFRender is a prototype-only entry point for the future 10.8 PDF
// comparison. It renders one PDF to per-page PNGs and does not touch the
// existing images/replay pipelines.
func runPDFRender(ctx context.Context, args []string, out io.Writer) int {
	if len(args) == 1 && (args[0] == "-h" || args[0] == "--help") {
		fmt.Fprintln(out, pdfRenderUsage)
		return 0
	}
	input, output, dpi, err := parsePDFRenderArgs(args)
	if err != nil {
		fmt.Fprintln(out, pdfRenderUsage)
		return 1
	}
	files, err := pdfrender.RenderFileToDir(ctx, input, output, pdfrender.Options{DPI: dpi})
	if err != nil {
		fmt.Fprintln(out, err)
		if ctx.Err() != nil {
			return 130
		}
		return 1
	}
	for _, path := range files {
		fmt.Fprintln(out, path)
	}
	fmt.Fprintf(out, "rendered %d page(s) -> %s\n", len(files), output)
	return 0
}

// parsePDFRenderArgs accepts flags before or after the single input path,
// matching the existing "images a.png b.png [--output dir]" convention while
// keeping the single path first in the usage line.
func parsePDFRenderArgs(args []string) (input, output string, dpi int, err error) {
	output = "output/pdf-pages"
	dpi = pdfrender.DefaultDPI
	var positional []string
	usageErr := fmt.Errorf("invalid arguments")
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--output" || a == "-output":
			i++
			if i >= len(args) {
				return "", "", 0, usageErr
			}
			output = args[i]
		case strings.HasPrefix(a, "--output="):
			output = strings.TrimPrefix(a, "--output=")
		case a == "--dpi" || a == "-dpi":
			i++
			if i >= len(args) {
				return "", "", 0, usageErr
			}
			dpi, err = strconv.Atoi(args[i])
			if err != nil {
				return "", "", 0, usageErr
			}
		case strings.HasPrefix(a, "--dpi="):
			dpi, err = strconv.Atoi(strings.TrimPrefix(a, "--dpi="))
			if err != nil {
				return "", "", 0, usageErr
			}
		case strings.HasPrefix(a, "-"):
			return "", "", 0, usageErr
		default:
			positional = append(positional, a)
		}
	}
	if len(positional) != 1 || output == "" {
		return "", "", 0, usageErr
	}
	return positional[0], output, dpi, nil
}
