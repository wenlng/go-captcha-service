package helper

import (
	"bytes"
	"encoding/binary"
	"hash/crc32"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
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

func TestIsSubPath(t *testing.T) {
	root := filepath.Join(t.TempDir(), "resources")

	tests := []struct {
		name string
		path string
		want bool
	}{
		{"root itself", root, true},
		{"root with trailing separator", root + string(filepath.Separator), true},
		{"direct child", filepath.Join(root, "a.png"), true},
		{"nested child", filepath.Join(root, "dir", "a.png"), true},
		{"dot-dot resolved inside", root + "/dir/../a.png", true},
		{"parent", filepath.Dir(root), false},
		{"dot-dot escape", root + "/../etc/passwd", false},
		{"sibling with common prefix", root + "-backup/x", false},
		{"sibling with common prefix via dot-dot", root + "/../resources-backup/x", false},
		{"unrelated absolute path", "/etc/passwd", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, IsSubPath(tt.path, root))
		})
	}
}

func TestResourceFilePath(t *testing.T) {
	chdirTemp(t)
	root := GetResourceDirAbsPath()

	p, err := ResourceFilePath("images", "a.png")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "images", "a.png"), p)

	// An absolute file name is joined onto the resource directory, not used as is.
	p, err = ResourceFilePath("", "/etc/passwd")
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(root, "etc", "passwd"), p)

	for _, tc := range []struct{ dir, file string }{
		{"../../etc", "passwd"},
		{"", "../outside.png"},
		{"images", "../../outside.png"},
		{"../resources-backup", "a.png"},
		{"", ""},
		{".", "."},
		{"images", ".."},
	} {
		_, err := ResourceFilePath(tc.dir, tc.file)
		assert.Error(t, err, "dir=%q file=%q", tc.dir, tc.file)
	}
}

func TestCheckImageConfig(t *testing.T) {
	assert.NoError(t, CheckImageConfig(bytes.NewReader(pngWithSize(t, 300, 200))))
	assert.NoError(t, CheckImageConfig(bytes.NewReader(pngWithSize(t, MaxImageWidth, MaxImageHeight))))
	assert.Error(t, CheckImageConfig(bytes.NewReader(pngWithSize(t, MaxImageWidth+1, 1))))
	assert.Error(t, CheckImageConfig(bytes.NewReader(pngWithSize(t, 1, MaxImageHeight+1))))
	assert.Error(t, CheckImageConfig(bytes.NewReader(pngWithSize(t, 100000, 100000))))
	assert.Error(t, CheckImageConfig(bytes.NewReader([]byte("not an image"))))
}

func TestLoadImageDataRejectsOversizedImage(t *testing.T) {
	dir := t.TempDir()
	p := filepath.Join(dir, "bomb.png")
	require.NoError(t, os.WriteFile(p, pngWithSize(t, 100000, 100000), 0o644))

	_, err := LoadImageData(p)
	assert.Error(t, err)
}

func TestLoadImageDataUsesContentFormat(t *testing.T) {
	dir := t.TempDir()

	// Upper-case extension, and a PNG stored under a .jpg name: the decoder
	// is chosen from the content, not the extension.
	for _, name := range []string{"UPPER.PNG", "png-named.jpg"} {
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, pngWithSize(t, 1, 1), 0o644))
		img, err := LoadImageData(p)
		require.NoError(t, err, name)
		assert.Equal(t, 1, img.Bounds().Dx(), name)
	}

	p := filepath.Join(dir, "not-an-image.png")
	require.NoError(t, os.WriteFile(p, []byte("GIF89a not supported"), 0o644))
	_, err := LoadImageData(p)
	assert.Error(t, err)
}
