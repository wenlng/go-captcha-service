package gocaptcha

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha/config"
)

// The loaders must refuse paths outside the resource directory even if the
// configuration was never passed through config.Validate.
func TestResourceLoadersRejectEscapingPaths(t *testing.T) {
	dir := t.TempDir()
	old, err := os.Getwd()
	require.NoError(t, err)
	require.NoError(t, os.Chdir(dir))
	t.Cleanup(func() { _ = os.Chdir(old) })

	require.NoError(t, os.WriteFile(filepath.Join(dir, "outside.ttf"), []byte("x"), 0o644))

	escape := config.ResourceFileConfig{FileDir: "..", FileMaps: map[string]string{"a": "outside.ttf"}}

	_, err = genRotateResources(config.RotateConfig{}, config.ResourceConfig{MasterImage: escape})
	assert.ErrorContains(t, err, "outside the resource directory")

	_, err = genSlideResources(config.SlideConfig{}, config.ResourceConfig{MasterImage: escape})
	assert.ErrorContains(t, err, "outside the resource directory")

	_, err = genSlideResources(config.SlideConfig{}, config.ResourceConfig{TileImage: config.ResourceMultiFileConfig{
		FileDir:    "..",
		FileMaps:   map[string]string{"a": "outside.ttf"},
		FileMaps02: map[string]string{"a": "outside.ttf"},
		FileMaps03: map[string]string{"a": "outside.ttf"},
	}})
	assert.ErrorContains(t, err, "outside the resource directory")

	_, err = genClickResources(config.ClickConfig{}, config.ResourceConfig{Font: escape})
	assert.ErrorContains(t, err, "outside the resource directory")

	_, err = genClickResources(config.ClickConfig{}, config.ResourceConfig{ThumbImage: escape})
	assert.ErrorContains(t, err, "outside the resource directory")

	_, err = setupClickShapeCapt(config.ClickConfig{}, config.ResourceConfig{ShapeImage: escape})
	assert.ErrorContains(t, err, "outside the resource directory")
}
