package logic

import (
	"bytes"
	"context"
	"encoding/binary"
	"golang.org/x/image/font/gofont/goregular"
	"hash/crc32"
	"image"
	"image/jpeg"
	"image/png"
	"mime/multipart"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/zap"
)

// chdirTemp switches the working directory (and with it the resource
// directory) to a fresh temporary directory for the duration of the test.
func chdirTemp(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	old, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(old) })
	return dir
}

// pngWithSize returns a valid 1x1 PNG whose IHDR declares width x height.
func pngWithSize(t *testing.T, width, height uint32) []byte {
	t.Helper()
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 1, 1))))
	b := buf.Bytes()
	binary.BigEndian.PutUint32(b[16:], width)
	binary.BigEndian.PutUint32(b[20:], height)
	binary.BigEndian.PutUint32(b[29:], crc32.ChecksumIEEE(b[12:29]))
	return b
}

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

// fileHeaders builds multipart file headers as the HTTP server would see them.
func fileHeaders(t *testing.T, files map[string][]byte) []*multipart.FileHeader {
	t.Helper()
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	for name, data := range files {
		fw, err := mw.CreateFormFile("files", name)
		require.NoError(t, err)
		_, err = fw.Write(data)
		require.NoError(t, err)
	}
	require.NoError(t, mw.Close())

	form, err := multipart.NewReader(&body, mw.Boundary()).ReadForm(1 << 20)
	require.NoError(t, err)
	t.Cleanup(func() { _ = form.RemoveAll() })
	return form.File["files"]
}

func newTestResourceLogic() *ResourceLogic {
	return &ResourceLogic{logger: zap.NewNop()}
}

func TestSaveResourceFileTypes(t *testing.T) {
	dir := chdirTemp(t)
	rl := newTestResourceLogic()
	ctx := context.Background()

	okPNG := pngWithSize(t, 300, 220)
	var jpg bytes.Buffer
	require.NoError(t, jpeg.Encode(&jpg, image.NewRGBA(image.Rect(0, 0, 4, 4)), nil))

	ret, allDone, err := rl.SaveResource(ctx, "images", fileHeaders(t, map[string][]byte{
		"a.png":  okPNG,
		"b.JPG":  jpg.Bytes(),
		"c.ttf":  goregular.TTF,
		"d.otf":  goregular.TTF,
		"e.jpeg": jpg.Bytes(),
	}))
	require.NoError(t, err)
	assert.True(t, ret)
	assert.True(t, allDone)
	for _, f := range []string{"a.png", "b.JPG", "c.ttf", "d.otf", "e.jpeg"} {
		assert.FileExists(t, filepath.Join(dir, "resources", "images", f))
	}

	rejected := map[string][]byte{
		"shell.sh":       []byte("#!/bin/sh\necho pwned\n"),
		"page.html":      []byte("<html><script>alert(1)</script></html>"),
		"noext":          okPNG,
		"fake.png":       []byte("<html>not a png</html>"),
		"jpeg-as.png":    jpg.Bytes(),
		"png-as.jpg":     okPNG,
		"bomb.png":       pngWithSize(t, 100000, 100000),
		"fake.ttf":       []byte("MZ\x90\x00not a font"),
		"truncated.ttf":  []byte("\x00\x01"),
		"cff.otf":        []byte("OTTOrest-of-font"),
		"corrupt.ttf":    []byte("\x00\x01\x00\x00not-really-a-font"),
		"svg-image.jpeg": []byte("<svg xmlns='http://www.w3.org/2000/svg'/>"),
	}
	for name, data := range rejected {
		t.Run("reject "+name, func(t *testing.T) {
			ret, _, err := rl.SaveResource(ctx, "rejected", fileHeaders(t, map[string][]byte{name: data}))
			assert.False(t, ret)
			assert.ErrorIs(t, err, ErrUnsupportedResourceType)
			assert.NoFileExists(t, filepath.Join(dir, "resources", "rejected", name))
		})
	}

	t.Run("one bad file rejects the whole upload", func(t *testing.T) {
		ret, _, err := rl.SaveResource(ctx, "mixed", fileHeaders(t, map[string][]byte{
			"good.png": okPNG,
			"bad.exe":  []byte("MZ"),
		}))
		assert.False(t, ret)
		assert.ErrorIs(t, err, ErrUnsupportedResourceType)
		assert.NoFileExists(t, filepath.Join(dir, "resources", "mixed", "good.png"))
	})
}

func TestSaveResourceDoesNotOverwrite(t *testing.T) {
	dir := chdirTemp(t)
	rl := newTestResourceLogic()
	ctx := context.Background()

	existing := filepath.Join(dir, "resources", "images", "a.png")
	original := pngWithSize(t, 1, 1)
	writeFile(t, existing, original)

	ret, allDone, err := rl.SaveResource(ctx, "images", fileHeaders(t, map[string][]byte{
		"a.png": pngWithSize(t, 2, 2),
		"b.png": pngWithSize(t, 3, 3),
	}))
	assert.True(t, ret)
	assert.False(t, allDone)
	assert.Error(t, err)

	got, err := os.ReadFile(existing)
	require.NoError(t, err)
	assert.Equal(t, original, got, "existing file must not be overwritten")
	assert.FileExists(t, filepath.Join(dir, "resources", "images", "b.png"))
}

func TestGetResourceListContainment(t *testing.T) {
	dir := chdirTemp(t)
	rl := newTestResourceLogic()
	ctx := context.Background()

	writeFile(t, filepath.Join(dir, "resources", "images", "a.png"), []byte("a"))
	writeFile(t, filepath.Join(dir, "resources-backup", "secret.txt"), []byte("s"))
	writeFile(t, filepath.Join(dir, "outside.txt"), []byte("o"))

	list, err := rl.GetResourceList(ctx, "images")
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join("images", "a.png")}, list)

	list, err = rl.GetResourceList(ctx, ".")
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join("images", "a.png")}, list)

	// An absolute path is interpreted relative to the resource directory.
	list, err = rl.GetResourceList(ctx, "/images")
	require.NoError(t, err)
	assert.Equal(t, []string{filepath.Join("images", "a.png")}, list)

	for _, p := range []string{"..", "../resources-backup", "../resources-backup/secret.txt", "images/../../outside.txt"} {
		list, err := rl.GetResourceList(ctx, p)
		assert.Error(t, err, p)
		assert.Nil(t, list, p)
	}
}

func TestDelResourceContainment(t *testing.T) {
	dir := chdirTemp(t)
	rl := newTestResourceLogic()
	ctx := context.Background()

	inside := filepath.Join(dir, "resources", "images", "a.png")
	sibling := filepath.Join(dir, "resources-backup", "x")
	outside := filepath.Join(dir, "outside.txt")
	writeFile(t, inside, []byte("a"))
	writeFile(t, sibling, []byte("s"))
	writeFile(t, outside, []byte("o"))

	for _, p := range []string{"../resources-backup/x", "../outside.txt", "images/../../outside.txt", ".", ""} {
		ret, err := rl.DelResource(ctx, p)
		assert.Error(t, err, p)
		assert.False(t, ret, p)
	}
	assert.FileExists(t, sibling)
	assert.FileExists(t, outside)

	ret, err := rl.DelResource(ctx, "images/a.png")
	require.NoError(t, err)
	assert.True(t, ret)
	assert.NoFileExists(t, inside)

	ret, err = rl.DelResource(ctx, "images/a.png")
	assert.NoError(t, err)
	assert.False(t, ret)
}
