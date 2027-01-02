// Package pdfrender renders PDF pages into opaque RGB images using PDFium
// compiled to WebAssembly and executed by the pure Go wazero runtime.
//
// The PDFium module is embedded in the binary, so builds keep CGO_ENABLED=0 and
// single-file distribution on Windows and macOS without shipping a DLL/dylib.
// PDFium runs inside a WebAssembly sandbox with no host filesystem mounts; PDF
// bytes are passed in memory.
package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"image/png"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
)

const (
	// DefaultDPI matches a common 2x screen rendering scale. It is a
	// prototype default; the 10.8 comparison rules still need to be decided.
	DefaultDPI = 144
	// MaxPixels matches internal/comparison's per-region pixel ceiling.
	MaxPixels   = 12_000_000
	maxPDFBytes = 256 << 20
)

var (
	errPDF   = errors.New("PDF 缺失、为空、已加密或超出大小限制")
	errLimit = errors.New("PDF 页面尺寸超出单页像素上限")
)

// Options controls page rendering. Zero DPI selects DefaultDPI.
type Options struct {
	DPI      int
	Password string
}

// Page is a rendered page composited onto an opaque white background.
type Page struct {
	Number int // 1-based page number
	Width  int
	Height int
	Image  *image.RGBA
}

// Renderer owns one initialized PDFium WebAssembly pool/instance. A Renderer
// is safe for sequential use; Render serializes calls.
type Renderer struct {
	pool     pdfium.Pool
	instance pdfium.Pdfium
	mu       sync.Mutex
	closed   bool
}

// New initializes the embedded PDFium WebAssembly runtime. Cancellation before
// the worker is ready aborts initialization.
func New(ctx context.Context) (*Renderer, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	pool, err := webassembly.Init(webassembly.Config{
		MinIdle:  1,
		MaxIdle:  1,
		MaxTotal: 1,
		// No host filesystem is exposed to PDFium. Input is passed as bytes.
		FSConfig: wazero.NewFSConfig(),
		Stdout:   io.Discard,
		Stderr:   io.Discard,
	})
	if err != nil {
		return nil, fmt.Errorf("无法初始化 PDFium：%w", err)
	}
	instance, err := pool.GetInstanceWithContext(ctx)
	if err != nil {
		_ = pool.Close()
		return nil, fmt.Errorf("无法初始化 PDFium：%w", err)
	}
	return &Renderer{pool: pool, instance: instance}, nil
}

// Close releases the PDFium instance and WebAssembly runtime. It is idempotent.
func (r *Renderer) Close() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r == nil || r.closed {
		return nil
	}
	r.closed = true
	var a, b error
	if r.instance != nil {
		a = r.instance.Close()
		r.instance = nil
	}
	if r.pool != nil {
		b = r.pool.Close()
		r.pool = nil
	}
	return errors.Join(a, b)
}

// Render opens a PDF from memory and emits pages in order. Pages are flattened
// onto white so saved PNGs are opaque, matching the existing image pipeline
// (decodePNG composites transparent PNGs onto white). PDFium's bitmap has
// straight alpha, so it is viewed as NRGBA before draw.Over.
func (r *Renderer) Render(ctx context.Context, data []byte, o Options, emit func(Page) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(data) == 0 {
		return errPDF
	}
	dpi := o.DPI
	if dpi == 0 {
		dpi = DefaultDPI
	}
	if dpi < 1 || dpi > 600 {
		return errors.New("渲染 DPI 应在 1 至 600 之间")
	}
	if emit == nil {
		return errors.New("缺少页面接收函数")
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.instance == nil {
		return errors.New("PDFium 渲染器已关闭")
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	request := &requests.OpenDocument{File: &data}
	if o.Password != "" {
		password := o.Password
		request.Password = &password
	}
	document, err := r.instance.OpenDocument(request)
	if err != nil {
		return fmt.Errorf("无法打开 PDF：%w", err)
	}
	defer func() {
		_, _ = r.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
	}()

	count, err := r.instance.FPDF_GetPageCount(&requests.FPDF_GetPageCount{Document: document.Document})
	if err != nil {
		return fmt.Errorf("无法读取 PDF 页数：%w", err)
	}
	for i := 0; i < count.PageCount; i++ {
		if err := ctx.Err(); err != nil {
			return err
		}
		pageRequest := requests.Page{ByIndex: &requests.PageByIndex{Document: document.Document, Index: i}}
		size, err := r.instance.GetPageSizeInPixels(&requests.GetPageSizeInPixels{Page: pageRequest, DPI: dpi})
		if err != nil {
			return fmt.Errorf("无法读取第 %d 页尺寸：%w", i+1, err)
		}
		if size.Width < 1 || size.Height < 1 || int64(size.Width)*int64(size.Height) > MaxPixels {
			return fmt.Errorf("%w：第 %d 页 %dx%d 像素", errLimit, i+1, size.Width, size.Height)
		}
		img, err := r.renderPage(pageRequest, dpi)
		if err != nil {
			return fmt.Errorf("第 %d 页渲染失败：%w", i+1, err)
		}
		if err := emit(Page{Number: i + 1, Width: img.Rect.Dx(), Height: img.Rect.Dy(), Image: img}); err != nil {
			return err
		}
	}
	return nil
}

// renderPage renders one page and copies it out of WebAssembly memory before
// cleaning up the PDFium bitmap.
func (r *Renderer) renderPage(page requests.Page, dpi int) (*image.RGBA, error) {
	rendered, err := r.instance.RenderPageInDPI(&requests.RenderPageInDPI{Page: page, DPI: dpi})
	if err != nil {
		return nil, err
	}
	defer rendered.Cleanup()
	src, ok := rendered.Result.RenderedImage.(*image.RGBA)
	if !ok || src == nil {
		return nil, errors.New("PDFium 未返回 RGBA 图像")
	}
	out := image.NewRGBA(src.Rect)
	draw.Draw(out, out.Rect, image.White, image.Point{}, draw.Src)
	// PDFium bitmap pixels are straight alpha; image.NRGBA tells draw.Over
	// not to treat them as premultiplied.
	straight := &image.NRGBA{Pix: src.Pix, Stride: src.Stride, Rect: src.Rect}
	draw.Draw(out, out.Rect, straight, straight.Rect.Min, draw.Over)
	return out, nil
}

// RenderFileToDir renders every page of pdfPath into outDir as opaque PNGs
// named page-0001.png, page-0002.png, .... It creates outDir if needed and
// refuses to overwrite an existing page PNG. On failure it removes PNGs it
// created during this call.
func RenderFileToDir(ctx context.Context, pdfPath, outDir string, o Options) ([]string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	info, err := os.Lstat(pdfPath)
	if err != nil || !info.Mode().IsRegular() || info.Size() == 0 || info.Size() > maxPDFBytes {
		return nil, errPDF
	}
	data, err := os.ReadFile(pdfPath)
	if err != nil || len(data) == 0 || len(data) > maxPDFBytes {
		return nil, errPDF
	}
	if outDir == "" {
		return nil, errors.New("缺少输出目录")
	}
	if err := os.MkdirAll(outDir, 0700); err != nil {
		return nil, errors.New("无法创建输出目录，请检查权限和磁盘空间")
	}
	renderer, err := New(ctx)
	if err != nil {
		return nil, err
	}
	defer renderer.Close()

	var created []string
	cleanup := func() {
		for _, path := range created {
			_ = os.Remove(path)
		}
	}
	err = renderer.Render(ctx, data, o, func(page Page) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		name := fmt.Sprintf("page-%04d.png", page.Number)
		path := filepath.Join(outDir, name)
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if err != nil {
			return fmt.Errorf("无法写入 %s：%w", name, err)
		}
		enc := png.Encoder{CompressionLevel: png.DefaultCompression}
		encodeErr := enc.Encode(f, page.Image)
		closeErr := f.Close()
		if encodeErr != nil || closeErr != nil {
			_ = os.Remove(path)
			return fmt.Errorf("无法写入 %s：%w", name, errors.Join(encodeErr, closeErr))
		}
		created = append(created, path)
		return nil
	})
	if err != nil {
		cleanup()
		return nil, err
	}
	return created, nil
}
