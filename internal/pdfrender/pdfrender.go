// Package pdfrender renders PDF pages into opaque RGB images using PDFium
// compiled to WebAssembly and executed by the pure Go wazero runtime.
//
// The PDFium module is embedded in the binary, so builds keep CGO_ENABLED=0 and
// single-file distribution on Windows and macOS without shipping a DLL/dylib.
// PDFium runs inside a WebAssembly sandbox with no host filesystem mounts; PDF
// bytes are passed in memory and no temporary files are created.
package pdfrender

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/draw"
	"io"
	"os"
	"strings"
	"sync"

	"github.com/klippa-app/go-pdfium"
	"github.com/klippa-app/go-pdfium/enums"
	"github.com/klippa-app/go-pdfium/requests"
	"github.com/klippa-app/go-pdfium/webassembly"
	"github.com/tetratelabs/wazero"
)

const (
	// DefaultDPI matches a common 2x screen rendering scale.
	DefaultDPI = 144
	// MaxPixels matches internal/comparison's per-region pixel ceiling.
	MaxPixels = 12_000_000
	// MaxPDFBytes caps each input PDF read into memory.
	MaxPDFBytes = 256 << 20

	// RendererName and the version constants are recorded in PDF comparison
	// snapshots. They describe the exact PDFium module shipped by go-pdfium.
	RendererName     = "pdfium-wasm"
	GoPDFiumVersion  = "v1.21.6"
	PDFiumVersion    = "chromium/8111 (a50f1a595)"
	PDFiumWASMSHA256 = "f418f31e8d51cbc3619730ceb536ff45edcfd1548c57406c56af3b752d42dada"
	WazeroVersion    = "v1.12.0"
)

// Metadata identifies the embedded renderer for reports and snapshots.
type Metadata struct {
	Renderer   string `json:"renderer"`
	GoPDFium   string `json:"goPdfium"`
	PDFium     string `json:"pdfium"`
	WASMSHA256 string `json:"wasmSha256"`
	Wazero     string `json:"wazero"`
}

// Info returns the pinned renderer metadata recorded in PDF snapshots.
func Info() Metadata {
	return Metadata{
		Renderer:   RendererName,
		GoPDFium:   GoPDFiumVersion,
		PDFium:     PDFiumVersion,
		WASMSHA256: PDFiumWASMSHA256,
		Wazero:     WazeroVersion,
	}
}

var (
	// ErrPDF rejects missing, non-regular, empty or oversized inputs.
	ErrPDF = errors.New("PDF 缺失、不是普通文件、为空或超出大小限制")
	// ErrEncrypted rejects encrypted PDFs unless a password is supplied.
	ErrEncrypted = errors.New("PDF 已加密，需要密码；命令行不提供密码输入")
	// ErrLimit rejects a page above the per-page pixel ceiling.
	ErrLimit = errors.New("PDF 页面尺寸超出单页像素上限")
)

// Options controls page rendering. Zero DPI selects DefaultDPI.
type Options struct {
	DPI int
	// Password is for a future desktop secure prompt and integration tests.
	// The CLI never accepts or prints a password.
	Password string
}

// Page is a rendered page composited onto an opaque white background. WidthPt,
// HeightPt and Rotation describe the page as rendered (rotation applied).
type Page struct {
	Number   int // 1-based page number
	Width    int
	Height   int
	WidthPt  float64
	HeightPt float64
	Rotation int // clockwise degrees: 0, 90, 180 or 270
	Image    *image.RGBA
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

// ReadFile validates and reads one regular PDF file into memory. Symlinks,
// empty files and files above MaxPDFBytes are rejected.
func ReadFile(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > MaxPDFBytes {
		return nil, ErrPDF
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, ErrPDF
	}
	defer f.Close()
	opened, err := f.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return nil, ErrPDF
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxPDFBytes+1))
	if err != nil || len(data) == 0 || len(data) > MaxPDFBytes {
		return nil, ErrPDF
	}
	return data, nil
}

// Render opens a PDF from memory and emits pages in order. Pages are flattened
// onto white so saved PNGs are opaque, matching the existing image pipeline
// (decodePNG composites transparent PNGs onto white). PDFium's bitmap has
// straight alpha, so it is viewed as NRGBA before draw.Over.
func (r *Renderer) Render(ctx context.Context, data []byte, o Options, emit func(Page) error) error {
	if ctx == nil {
		ctx = context.Background()
	}
	if len(data) == 0 || len(data) > MaxPDFBytes {
		return ErrPDF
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
		if strings.Contains(strings.ToLower(err.Error()), "password") {
			return ErrEncrypted
		}
		return fmt.Errorf("无法打开 PDF：%w", err)
	}
	defer func() {
		_, _ = r.instance.FPDF_CloseDocument(&requests.FPDF_CloseDocument{Document: document.Document})
	}()
	// Reject encrypted documents that happened to open with an empty user
	// password when no password was supplied by a trusted desktop prompt.
	security, err := r.instance.FPDF_GetSecurityHandlerRevision(&requests.FPDF_GetSecurityHandlerRevision{Document: document.Document})
	if err == nil && security.SecurityHandlerRevision != -1 && o.Password == "" {
		return ErrEncrypted
	}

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
			return fmt.Errorf("%w：第 %d 页 %dx%d 像素", ErrLimit, i+1, size.Width, size.Height)
		}
		points, err := r.instance.GetPageSize(&requests.GetPageSize{Page: pageRequest})
		if err != nil {
			return fmt.Errorf("无法读取第 %d 页尺寸：%w", i+1, err)
		}
		rotation, err := r.instance.FPDFPage_GetRotation(&requests.FPDFPage_GetRotation{Page: pageRequest})
		if err != nil {
			return fmt.Errorf("无法读取第 %d 页旋转：%w", i+1, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		img, err := r.renderPage(pageRequest, dpi)
		if err != nil {
			return fmt.Errorf("第 %d 页渲染失败：%w", i+1, err)
		}
		if err := emit(Page{
			Number: i + 1, Width: img.Rect.Dx(), Height: img.Rect.Dy(),
			WidthPt: points.Width, HeightPt: points.Height, Rotation: rotationDegrees(rotation.PageRotation),
			Image: img,
		}); err != nil {
			return err
		}
	}
	return nil
}

func rotationDegrees(rotation enums.FPDF_PAGE_ROTATION) int {
	switch rotation {
	case enums.FPDF_PAGE_ROTATION_90_CW:
		return 90
	case enums.FPDF_PAGE_ROTATION_180_CW:
		return 180
	case enums.FPDF_PAGE_ROTATION_270_CW:
		return 270
	default:
		return 0
	}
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
