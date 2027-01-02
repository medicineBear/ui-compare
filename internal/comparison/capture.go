package comparison

import (
	"context"
	"errors"
	"image"
	"path/filepath"
	"strings"
)

// Shared v1 structures are intentionally independent of the browser package.
type CaptureSnapshot = snapshot
type CaptureRegion = region
type CaptureTile = tile

func SaveSnapshot(dir string, snap *CaptureSnapshot) error {
	return SaveSnapshotContext(context.Background(), dir, snap)
}

func SaveSnapshotContext(ctx context.Context, dir string, snap *CaptureSnapshot) error {
	if snap == nil || (snap.Side != "before" && snap.Side != "after") {
		return errors.New("无效的采集方向")
	}
	if err := snap.validate(snap.Side); err != nil {
		return err
	}
	return writeJSON(ctx, filepath.Join(dir, snap.Side, "snapshot.json"), snap)
}

func tileName(name string) bool {
	return filepath.IsLocal(name) && !strings.ContainsAny(name, "/\\:") && filepath.Ext(name) == ".png"
}

// SaveTile receives only pixels that have already passed redaction checks.
func SaveTile(dir, name string, img image.Image) error {
	return SaveTileContext(context.Background(), dir, name, img)
}

func SaveTileContext(ctx context.Context, dir, name string, img image.Image) error {
	if !tileName(name) || img == nil || !validSize(img.Bounds().Dx(), img.Bounds().Dy()) {
		return errPNG
	}
	return writePNG(ctx, filepath.Join(dir, name), img)
}

func MeasureRegion(ctx context.Context, dir string, e *CaptureRegion) (covered, conflicts int, err error) {
	if e == nil || len(e.Size) != 2 || !validSize(e.Size[0], e.Size[1]) {
		return 0, 0, errPNG
	}
	for _, v := range e.Tiles {
		if !tileName(v.File) {
			return 0, 0, errPNG
		}
	}
	c, err := assemble(ctx, dir, e)
	if err != nil {
		return 0, 0, err
	}
	return c.info.Covered, c.info.Conflicts, nil
}
