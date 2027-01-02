//go:build ignore

// Command gen writes the synthetic PDF fixtures used by the PDF regression
// tests. All content is generated locally from scratch; no business documents,
// fonts or external tools are used. Run from the repository root:
//
//	go run internal/pdfrender/testdata/gen.go
package main

import (
	"bytes"
	"crypto/md5"
	"crypto/rc4"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type object struct {
	body   string
	stream []byte
	isStrm bool
}

type builder struct {
	objs []object
	root int
}

func (b *builder) add(body string) int {
	b.objs = append(b.objs, object{body: body})
	return len(b.objs)
}

func (b *builder) addStream(dict string, data []byte) int {
	b.objs = append(b.objs, object{body: dict, stream: data, isStrm: true})
	return len(b.objs)
}

func (b *builder) set(idx int, body string) { b.objs[idx-1].body = body }

func (b *builder) bytes(enc *encryption) []byte {
	var out bytes.Buffer
	out.WriteString("%PDF-1.7\n%\xE2\xE3\xCF\xD3\n")
	offsets := make([]int, len(b.objs))
	for i, obj := range b.objs {
		offsets[i] = out.Len()
		fmt.Fprintf(&out, "%d 0 obj\n", i+1)
		if obj.isStrm {
			data := append([]byte(nil), obj.stream...)
			if enc != nil {
				data = enc.encryptStream(i+1, data)
			}
			fmt.Fprintf(&out, "<< %s /Length %d >>\nstream\n", obj.body, len(data))
			out.Write(data)
			out.WriteString("\nendstream")
		} else {
			out.WriteString(obj.body)
		}
		out.WriteString("\nendobj\n")
	}
	xref := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(b.objs)+1)
	for _, off := range offsets {
		fmt.Fprintf(&out, "%010d 00000 n \n", off)
	}
	if enc != nil {
		fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R /Encrypt %d 0 R /ID [<%s> <%s>] >>\nstartxref\n%d\n%%%%EOF\n",
			len(b.objs)+1, b.root, enc.objNum, enc.idHex, enc.idHex, xref)
	} else {
		fmt.Fprintf(&out, "trailer\n<< /Size %d /Root %d 0 R >>\nstartxref\n%d\n%%%%EOF\n",
			len(b.objs)+1, b.root, xref)
	}
	return out.Bytes()
}

type encryption struct {
	objNum  int
	fileKey []byte
	idHex   string
	oHex    string
	uHex    string
}

var pad = []byte{
	0x28, 0xBF, 0x4E, 0x5E, 0x4E, 0x75, 0x8A, 0x41,
	0x64, 0x00, 0x4E, 0x56, 0xFF, 0xFA, 0x01, 0x08,
	0x2E, 0x2E, 0x00, 0xB6, 0xD0, 0x68, 0x3E, 0x80,
	0x2F, 0x0C, 0xA9, 0xFE, 0x64, 0x53, 0x69, 0x7A,
}

func padPassword(s string) []byte {
	out := make([]byte, 32)
	n := copy(out, []byte(s))
	copy(out[n:], pad)
	return out
}

func rc4Crypt(key, data []byte) []byte {
	c, err := rc4.NewCipher(key)
	if err != nil {
		panic(err)
	}
	out := make([]byte, len(data))
	c.XORKeyStream(out, data)
	return out
}

func makeEncryption(user, owner, id string) *encryption {
	permissions := int32(-4)
	ownerPad := padPassword(owner)
	if owner == "" {
		ownerPad = padPassword(user)
	}
	ownerSum := md5.Sum(ownerPad)
	ownerKey := ownerSum[:5]
	oEntry := rc4Crypt(ownerKey, padPassword(user))

	userPad := padPassword(user)
	input := append([]byte{}, userPad...)
	input = append(input, oEntry...)
	var pBytes [4]byte
	binary.LittleEndian.PutUint32(pBytes[:], uint32(permissions))
	input = append(input, pBytes[:]...)
	idBytes, err := hex.DecodeString(id)
	if err != nil {
		panic(err)
	}
	input = append(input, idBytes...)
	keySum := md5.Sum(input)
	fileKey := append([]byte{}, keySum[:5]...)
	uEntry := rc4Crypt(fileKey, pad)
	return &encryption{
		fileKey: fileKey,
		idHex:   id,
		oHex:    hex.EncodeToString(oEntry),
		uHex:    hex.EncodeToString(uEntry),
	}
}

func (e *encryption) encryptStream(objNum int, data []byte) []byte {
	var suffix [5]byte
	suffix[0] = byte(objNum)
	suffix[1] = byte(objNum >> 8)
	suffix[2] = byte(objNum >> 16)
	h := md5.New()
	h.Write(e.fileKey)
	h.Write(suffix[:])
	sum := h.Sum(nil)
	keyLen := min(len(e.fileKey)+5, 16)
	return rc4Crypt(sum[:keyLen], data)
}

type pageSpec struct {
	w, h     int
	resources string
	content  string
	extra    string
}

func buildPages(b *builder, pages []pageSpec, extraRes string) {
	catalog := b.add("")
	pagesObj := b.add("")
	font := b.add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	gs := b.add("<< /Type /ExtGState /ca 0.5 /CA 0.5 >>")
	var kids []string
	for _, p := range pages {
		content := b.addStream("", []byte(p.content))
		res := fmt.Sprintf("/Font << /F1 %d 0 R >> /ExtGState << /GS1 %d 0 R >>", font, gs)
		if p.resources != "" {
			res = p.resources
		}
		if extraRes != "" {
			res += " " + extraRes
		}
		page := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 %d %d] /Resources << %s >> /Contents %d 0 R %s >>",
			pagesObj, p.w, p.h, res, content, p.extra))
		kids = append(kids, fmt.Sprintf("%d 0 R", page))
	}
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesObj))
	b.set(pagesObj, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), len(kids)))
	b.root = catalog
}

func buildTextVector() []byte {
	b := &builder{}
	buildPages(b, []pageSpec{{
		w: 200, h: 100,
		content: "BT /F1 24 Tf 10 40 Td (Hello) Tj ET\n0 0 1 rg 130 20 50 30 re f\n0 1 0 RG 3 w 10 10 m 190 10 l S",
	}}, "")
	return b.bytes(nil)
}

func buildTransparent() []byte {
	b := &builder{}
	buildPages(b, []pageSpec{{
		w: 120, h: 120, extra: "/Group << /S /Transparency /CS /DeviceRGB >>",
		content: "q /GS1 gs 1 0 0 rg 20 20 80 80 re f Q",
	}}, "")
	return b.bytes(nil)
}

func buildImageSMask() []byte {
	b := &builder{}
	catalog := b.add("")
	pagesObj := b.add("")
	imgData := []byte{
		255, 0, 0, 0, 255, 0,
		0, 0, 255, 255, 0, 0,
	}
	maskData := []byte{255, 0, 255, 255}
	smask := b.addStream("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceGray /BitsPerComponent 8", maskData)
	img := b.addStream(fmt.Sprintf("/Type /XObject /Subtype /Image /Width 2 /Height 2 /ColorSpace /DeviceRGB /BitsPerComponent 8 /SMask %d 0 R", smask), imgData)
	gs := b.add("<< /Type /ExtGState /ca 0.5 /CA 0.5 >>")
	content := b.addStream("", []byte("q 80 0 0 80 20 20 cm /Im1 Do Q\nq /GS1 gs 0 1 0 rg 10 100 30 10 re f Q"))
	res := fmt.Sprintf("/XObject << /Im1 %d 0 R >> /ExtGState << /GS1 %d 0 R >>", img, gs)
	page := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 120 120] /Resources << %s >> /Contents %d 0 R >>", pagesObj, res, content))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesObj))
	b.set(pagesObj, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.root = catalog
	return b.bytes(nil)
}

func buildRotated() []byte {
	b := &builder{}
	buildPages(b, []pageSpec{{
		w: 200, h: 100, extra: "/Rotate 90",
		content: "0 0 1 rg 10 10 40 20 re f\n0 1 0 rg 150 60 40 30 re f",
	}}, "")
	return b.bytes(nil)
}

func buildMultipage(extraPage, changed bool) []byte {
	b := &builder{}
	pages := []pageSpec{
		{w: 100, h: 80, content: "BT /F1 12 Tf 5 30 Td (one) Tj ET"},
		{w: 60, h: 120, content: "0 0 1 rg 10 10 30 30 re f"},
	}
	if changed {
		pages[1].content = "1 0 0 rg 10 10 30 30 re f"
	}
	if extraPage {
		pages = append(pages, pageSpec{w: 120, h: 120, content: "0 1 0 rg 20 20 60 60 re f"})
	}
	buildPages(b, pages, "")
	return b.bytes(nil)
}

func buildCJK() []byte {
	b := &builder{}
	catalog := b.add("")
	pagesObj := b.add("")
	font := b.add(`<< /Type /Font /Subtype /Type0 /BaseFont /SimSun /Encoding /Identity-H /DescendantFonts [4 0 R] >>`)
	b.add(`<< /Type /Font /Subtype /CIDFontType2 /BaseFont /SimSun /CIDSystemInfo << /Registry (Adobe) /Ordering (Identity) /Supplement 0 >> /FontDescriptor 5 0 R /DW 1000 >>`)
	b.add(`<< /Type /FontDescriptor /FontName /SimSun /Flags 4 /FontBBox [0 -200 1000 900] /ItalicAngle 0 /Ascent 880 /Descent -120 /CapHeight 700 /StemV 80 >>`)
	content := b.addStream("", []byte("BT /F1 24 Tf 10 40 Td <4E2D6587> Tj ET"))
	page := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 200 100] /Resources << /Font << /F1 %d 0 R >> >> /Contents %d 0 R >>", pagesObj, font, content))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesObj))
	b.set(pagesObj, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	b.root = catalog
	return b.bytes(nil)
}

func buildOversize() []byte {
	b := &builder{}
	buildPages(b, []pageSpec{{w: 3000, h: 3000, content: "0 0 0 rg 0 0 10 10 re f"}}, "")
	return b.bytes(nil)
}

func buildEncrypted() []byte {
	b := &builder{}
	catalog := b.add("")
	pagesObj := b.add("")
	font := b.add("<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")
	gs := b.add("<< /Type /ExtGState /ca 0.5 /CA 0.5 >>")
	content := b.addStream("", []byte("BT /F1 25 Tf 10 40 Td (Secret) Tj ET"))
	page := b.add(fmt.Sprintf("<< /Type /Page /Parent %d 0 R /MediaBox [0 0 200 100] /Resources << /Font << /F1 %d 0 R >> /ExtGState << /GS1 %d 0 R >> >> /Contents %d 0 R >>",
		pagesObj, font, gs, content))
	b.set(catalog, fmt.Sprintf("<< /Type /Catalog /Pages %d 0 R >>", pagesObj))
	b.set(pagesObj, fmt.Sprintf("<< /Type /Pages /Kids [%d 0 R] /Count 1 >>", page))
	encNum := len(b.objs) + 1
	enc := makeEncryption("secret", "owner", "00112233445566778899aabbccddeeff")
	enc.objNum = encNum
	b.add(fmt.Sprintf("<< /Filter /Standard /V 1 /R 2 /Length 40 /P -4 /O <%s> /U <%s> >>", enc.oHex, enc.uHex))
	b.root = catalog
	return b.bytes(enc)
}

func main() {
	dir := "internal/pdfrender/testdata"
	if wd, err := os.Getwd(); err == nil && filepath.Base(wd) == "testdata" {
		dir = "."
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		panic(err)
	}
	files := map[string][]byte{
		"text_vector.pdf":       buildTextVector(),
		"transparent.pdf":       buildTransparent(),
		"image_smask.pdf":       buildImageSMask(),
		"rotated.pdf":           buildRotated(),
		"multipage.pdf":         buildMultipage(false, false),
		"multipage_changed.pdf": buildMultipage(false, true),
		"multipage_extra.pdf":   buildMultipage(true, false),
		"cjk_nonembedded.pdf":   buildCJK(),
		"oversize.pdf":          buildOversize(),
		"encrypted.pdf":         buildEncrypted(),
	}
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(dir, name), data, 0644); err != nil {
			panic(err)
		}
	}
}
