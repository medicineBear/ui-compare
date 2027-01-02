package comparison

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path/filepath"

	"ui-compare/internal/pdfrender"
)

const (
	pdfPagePrefix = "PDF 第 %d 页"
)

type pdfPageMeta struct {
	Page     int     `json:"page"`
	WidthPt  float64 `json:"widthPt"`
	HeightPt float64 `json:"heightPt"`
	Width    int     `json:"width"`
	Height   int     `json:"height"`
	Rotation int     `json:"rotation"`
}

type pdfMissingPage struct {
	Page        int    `json:"page"`
	MissingSide string `json:"missingSide"`
}

// pdfRenderMeta is stored as the shared snapshot environment. Both sides carry
// identical JSON so replay and pairing can verify the same rendering inputs.
type pdfRenderMeta struct {
	Kind            string                   `json:"kind"`
	DPI             int                      `json:"dpi"`
	Renderer        string                   `json:"renderer"`
	RendererVersion string                   `json:"rendererVersion"`
	PDFiumVersion   string                   `json:"pdfiumVersion"`
	WASMSHA256      string                   `json:"wasmSha256"`
	WazeroVersion   string                   `json:"wazeroVersion"`
	BeforePages     int                      `json:"beforePages"`
	AfterPages      int                      `json:"afterPages"`
	MissingPages    []pdfMissingPage         `json:"missingPages"`
	Pages           map[string][]pdfPageMeta `json:"pages"`
}

func normalizePDFOptions(o *Options) error {
	if o.Before == "" || o.After == "" {
		return errors.New("请选择旧版和新版 PDF")
	}
	if o.DPI == 0 {
		o.DPI = pdfrender.DefaultDPI
	}
	if o.DPI < 1 || o.DPI > 600 {
		return errors.New("渲染 DPI 应在 1 至 600 之间")
	}
	return nil
}

type renderedPDFSide struct {
	pages   []pdfPageMeta
	regions map[string]*region
	errors  []string
}

// generatePDF renders both PDFs with the same pdfrender.Renderer and writes v1
// snapshots into dir. Sensitive page PNGs are written only beneath the private
// task directory through writePNG/OutputRoot; no public temporary files or
// logs receive them. Missing pages become single-sided evidence instead of
// being skipped.
func generatePDF(ctx context.Context, o Options, dir string, update func(string, int) error) error {
	dpi := o.DPI
	if dpi == 0 {
		dpi = pdfrender.DefaultDPI
	}
	if dpi < 1 || dpi > 600 {
		return errors.New("渲染 DPI 应在 1 至 600 之间")
	}
	beforeData, err := pdfrender.ReadFile(o.Before)
	if err != nil {
		return fmt.Errorf("旧版 PDF：%w", err)
	}
	afterData, err := pdfrender.ReadFile(o.After)
	if err != nil {
		return fmt.Errorf("新版 PDF：%w", err)
	}
	renderer, err := pdfrender.New(ctx)
	if err != nil {
		return err
	}
	defer renderer.Close()

	before, err := renderPDFSide(ctx, renderer, beforeData, dpi, "before", "旧版", dir, 10, update)
	if err != nil {
		return err
	}
	after, err := renderPDFSide(ctx, renderer, afterData, dpi, "after", "新版", dir, 25, update)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}

	maxPages := max(len(before.pages), len(after.pages))
	missing := []pdfMissingPage{}
	for n := 1; n <= maxPages; n++ {
		key := fmt.Sprintf(pdfPagePrefix, n)
		beforeHas, afterHas := n <= len(before.pages), n <= len(after.pages)
		switch {
		case beforeHas && afterHas:
		case beforeHas && !afterHas:
			present := before.regions[key]
			delete(before.regions, key)
			present.Single = &Single{ID: key, Side: "before", Category: "removed"}
			present.Issues = append(present.Issues, fmt.Sprintf("missing page：新版缺少第 %d 页（旧版 %d 页，新版 %d 页）", n, len(before.pages), len(after.pages)))
			before.regions["Single-before-"+key] = present
			after.errors = append(after.errors, fmt.Sprintf("missing page：第 %d 页仅旧版存在（旧版 %d 页，新版 %d 页）", n, len(before.pages), len(after.pages)))
			missing = append(missing, pdfMissingPage{Page: n, MissingSide: "after"})
		case !beforeHas && afterHas:
			present := after.regions[key]
			delete(after.regions, key)
			present.Single = &Single{ID: key, Side: "after", Category: "added"}
			present.Issues = append(present.Issues, fmt.Sprintf("missing page：旧版缺少第 %d 页（旧版 %d 页，新版 %d 页）", n, len(before.pages), len(after.pages)))
			after.regions["Single-after-"+key] = present
			before.errors = append(before.errors, fmt.Sprintf("missing page：第 %d 页仅新版存在（旧版 %d 页，新版 %d 页）", n, len(before.pages), len(after.pages)))
			missing = append(missing, pdfMissingPage{Page: n, MissingSide: "before"})
		}
	}

	info := pdfrender.Info()
	env := pdfRenderMeta{
		Kind:            "pdf",
		DPI:             dpi,
		Renderer:        info.Renderer,
		RendererVersion: "go-pdfium " + info.GoPDFium,
		PDFiumVersion:   info.PDFium,
		WASMSHA256:      info.WASMSHA256,
		WazeroVersion:   info.Wazero,
		BeforePages:     len(before.pages),
		AfterPages:      len(after.pages),
		MissingPages:    missing,
		Pages: map[string][]pdfPageMeta{
			"before": before.pages,
			"after":  after.pages,
		},
	}
	scenario := fmt.Sprintf("PDF 双文件对比 · %s · %d DPI · 旧版 %d 页 / 新版 %d 页", info.Renderer, dpi, len(before.pages), len(after.pages))
	if len(missing) > 0 {
		scenario += " · 页数不一致"
	}
	for _, side := range []struct {
		name string
		side *renderedPDFSide
	}{{"before", before}, {"after", after}} {
		if err := ctx.Err(); err != nil {
			return err
		}
		snap := snapshot{
			Version: 1, Scenario: scenario, Side: side.name,
			Regions: side.side.regions, Errors: side.side.errors,
			Inventory: pdfInventory(side.side.pages), Env: env,
		}
		if snap.Errors == nil {
			snap.Errors = []string{}
		}
		if snap.Inventory == nil {
			snap.Inventory = []any{}
		}
		if err := snap.validate(side.name); err != nil {
			return err
		}
		if err := writeJSON(ctx, filepath.Join(dir, side.name, "snapshot.json"), snap); err != nil {
			return err
		}
	}
	return nil
}

func renderPDFSide(ctx context.Context, renderer *pdfrender.Renderer, data []byte, dpi int, side, label, dir string, percent int, update func(string, int) error) (*renderedPDFSide, error) {
	out := &renderedPDFSide{regions: map[string]*region{}, errors: []string{}}
	folder := filepath.Join(dir, side)
	err := renderer.Render(ctx, data, pdfrender.Options{DPI: dpi}, func(page pdfrender.Page) error {
		if err := update(fmt.Sprintf("渲染%s PDF 第 %d 页", label, page.Number), percent); err != nil {
			return err
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		name := fmt.Sprintf("page-%04d.png", page.Number)
		if err := writePNG(ctx, filepath.Join(folder, name), page.Image); err != nil {
			return err
		}
		meta := pdfPageMeta{
			Page: page.Number, WidthPt: page.WidthPt, HeightPt: page.HeightPt,
			Width: page.Width, Height: page.Height, Rotation: page.Rotation,
		}
		out.pages = append(out.pages, meta)
		key := fmt.Sprintf(pdfPagePrefix, page.Number)
		out.regions[key] = &region{
			Size:   []int{page.Width, page.Height},
			Tiles:  []tile{{File: name, X: 0, Y: 0}},
			Issues: []string{},
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("渲染%s PDF：%w", label, err)
	}
	return out, nil
}

func pdfInventory(pages []pdfPageMeta) []any {
	items := make([]any, 0, len(pages))
	for _, page := range pages {
		items = append(items, page)
	}
	return items
}

// cleanupPDFEvidence removes rendered page PNGs, derived diff images and v1
// snapshots from a failed or cancelled PDF task while retaining manifest.json,
// progress.json and report.html as the failure record. It uses OutputRoot so a
// replaced task directory is never followed.
func cleanupPDFEvidence(ctx context.Context, dir string) {
	root, err := OutputRoot(ctx, dir)
	if err != nil {
		return
	}
	defer root.Close()
	for _, name := range []string{"before", "after", "diff"} {
		entries, err := fs.ReadDir(root.FS(), name)
		if err != nil {
			continue
		}
		for _, entry := range entries {
			if entry.IsDir() {
				continue
			}
			_ = root.Remove(filepath.Join(name, entry.Name()))
		}
	}
}
