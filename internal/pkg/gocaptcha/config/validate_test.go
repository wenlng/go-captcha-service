package config

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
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

func writeFile(t *testing.T, path string, data []byte) {
	t.Helper()
	require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
	require.NoError(t, os.WriteFile(path, data, 0o644))
}

func TestValidateResourcePaths(t *testing.T) {
	dir := chdirTemp(t)
	writeFile(t, filepath.Join(dir, "resources", "images", "ok.png"), pngWithSize(t, 300, 220))
	writeFile(t, filepath.Join(dir, "resources", "images", "bomb.png"), pngWithSize(t, 100000, 100000))
	writeFile(t, filepath.Join(dir, "resources", "fonts", "a.ttf"), []byte("\x00\x01\x00\x00font"))
	// Files outside the resource directory that an attacker might target.
	writeFile(t, filepath.Join(dir, "secret.png"), pngWithSize(t, 10, 10))
	writeFile(t, filepath.Join(dir, "resources-backup", "x.png"), pngWithSize(t, 10, 10))

	withMaster := func(fileDir, file string) CaptchaConfig {
		cfg := DefaultConfig()
		cfg.Resources.MasterImage = ResourceFileConfig{FileDir: fileDir, FileMaps: map[string]string{"a": file}}
		return cfg
	}

	assert.NoError(t, Validate(withMaster("./images/", "ok.png")))

	cfg := DefaultConfig()
	cfg.Resources.Font = ResourceFileConfig{FileDir: "fonts", FileMaps: map[string]string{"a": "a.ttf"}}
	assert.NoError(t, Validate(cfg))

	for name, c := range map[string]CaptchaConfig{
		"escaping file_dir":           withMaster("..", "secret.png"),
		"escaping file name":          withMaster("images", "../../secret.png"),
		"sibling dir with prefix":     withMaster("../resources-backup", "x.png"),
		"deep escape to system files": withMaster("../../../../../../../../etc", "hosts"),
		"oversized image":             withMaster("images", "bomb.png"),
		"missing file":                withMaster("images", "missing.png"),
	} {
		t.Run(name, func(t *testing.T) {
			assert.Error(t, Validate(c))
		})
	}

	t.Run("escaping font file_dir", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Resources.Font = ResourceFileConfig{FileDir: "../../etc", FileMaps: map[string]string{"a": "hosts"}}
		assert.Error(t, Validate(cfg))
	})

	t.Run("escaping tile file_maps_03", func(t *testing.T) {
		cfg := DefaultConfig()
		cfg.Resources.TileImage = ResourceMultiFileConfig{
			FileDir:    "images",
			FileMaps:   map[string]string{"a": "ok.png"},
			FileMaps02: map[string]string{"a": "ok.png"},
			FileMaps03: map[string]string{"a": "../../secret.png"},
		}
		assert.Error(t, Validate(cfg))
	})

	t.Run("UnMarshalConfig validates", func(t *testing.T) {
		dc := &DynamicCaptchaConfig{Config: DefaultConfig()}
		raw, err := json.Marshal(withMaster("..", "secret.png"))
		require.NoError(t, err)
		assert.Error(t, dc.UnMarshalConfig(string(raw)))
		assert.Empty(t, dc.Get().Resources.MasterImage.FileMaps)
	})
}
