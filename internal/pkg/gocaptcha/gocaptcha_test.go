package gocaptcha

import (
	"fmt"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha/config"
)

// TestHotSetupConcurrentWithReads runs hot reloads while requests look up
// captcha instances. Run with -race: unsynchronised map access is a data race
// and, at runtime, a fatal "concurrent map read and map write".
func TestHotSetupConcurrentWithReads(t *testing.T) {
	gc, err := Setup(&config.DynamicCaptchaConfig{Config: config.DefaultConfig()})
	require.NoError(t, err)

	stop := make(chan struct{})
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				for _, id := range []string{"click-default-ch", "click-shape-default", "slide-default", "drag-default", "rotate-default", "new-slide"} {
					gc.GetCaptTypeWithKey(id)
					gc.GetClickInstanceWithKey(id)
					gc.GetClickShapeInstanceWithKey(id)
					gc.GetSlideInstanceWithKey(id)
					gc.GetDragInstanceWithKey(id)
					gc.GetRotateInstanceWithKey(id)
				}
			}
		}()
	}

	// Two overlapping reloads. A new resources version forces every instance
	// to be rebuilt, and a new id adds keys to the maps.
	var reloads sync.WaitGroup
	for v := 0; v < 2; v++ {
		reloads.Add(1)
		go func(v int) {
			defer reloads.Done()
			cnf := config.DefaultConfig()
			cnf.Resources.Version = fmt.Sprintf("reload-%d", v)
			cnf.Builder.SlideConfigMaps["new-slide"] = cnf.Builder.SlideConfigMaps["slide-default"]
			assert.NoError(t, gc.HotSetup(&config.DynamicCaptchaConfig{Config: cnf}))
		}(v)
	}
	reloads.Wait()
	close(stop)
	wg.Wait()

	require.NotNil(t, gc.GetSlideInstanceWithKey("new-slide"))
}
