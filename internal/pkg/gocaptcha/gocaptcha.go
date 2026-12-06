/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package gocaptcha

import (
	"sync"

	"github.com/wenlng/go-captcha-service/internal/consts"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha/config"
)

const (
	LanguageNameChinese = "chinese"
	LanguageNameEnglish = "english"
)

// GoCaptcha .
type GoCaptcha struct {
	DynamicCnf *config.DynamicCaptchaConfig

	clickInstanceMaps      map[string]*ClickCaptInstance
	clickShapeInstanceMaps map[string]*ClickCaptInstance
	slideInstanceMaps      map[string]*SlideCaptInstance
	dragInstanceMaps       map[string]*SlideCaptInstance
	rotateInstanceMaps     map[string]*RotateCaptInstance
	keyMaps                map[string]int

	// mu guards keyMaps and every instance map. Readers run on every
	// request while hot reloads write, so all access must hold it.
	mu sync.RWMutex
	// reloadMu serialises HotSetup so that overlapping reloads cannot mix
	// instances from different configurations. Requests never take it.
	reloadMu sync.Mutex
}

// newGoCaptcha .
func newGoCaptcha() *GoCaptcha {
	return &GoCaptcha{
		clickInstanceMaps:      make(map[string]*ClickCaptInstance, 0),
		clickShapeInstanceMaps: make(map[string]*ClickCaptInstance, 0),
		slideInstanceMaps:      make(map[string]*SlideCaptInstance, 0),
		dragInstanceMaps:       make(map[string]*SlideCaptInstance, 0),
		rotateInstanceMaps:     make(map[string]*RotateCaptInstance, 0),
		keyMaps:                make(map[string]int),
	}
}

// GetCaptTypeWithKey .
func (gc *GoCaptcha) GetCaptTypeWithKey(key string) int {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	t, ok := gc.keyMaps[key]
	if ok {
		return t
	}

	return consts.GoCaptchaTypeUnknown
}

// GetClickInstanceWithKey .
func (gc *GoCaptcha) GetClickInstanceWithKey(key string) *ClickCaptInstance {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.clickInstanceMaps[key]
}

// GetClickShapeInstanceWithKey .
func (gc *GoCaptcha) GetClickShapeInstanceWithKey(key string) *ClickCaptInstance {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.clickShapeInstanceMaps[key]
}

// GetSlideInstanceWithKey .
func (gc *GoCaptcha) GetSlideInstanceWithKey(key string) *SlideCaptInstance {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.slideInstanceMaps[key]
}

// GetDragInstanceWithKey .
func (gc *GoCaptcha) GetDragInstanceWithKey(key string) *SlideCaptInstance {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.dragInstanceMaps[key]
}

// GetRotateInstanceWithKey .
func (gc *GoCaptcha) GetRotateInstanceWithKey(key string) *RotateCaptInstance {
	gc.mu.RLock()
	defer gc.mu.RUnlock()
	return gc.rotateInstanceMaps[key]
}

// UpdateClickInstance .
func (gc *GoCaptcha) UpdateClickInstance(configMaps map[string]config.ClickConfig, resources config.ResourceConfig) error {
	for key, cnf := range configMaps {
		gc.mu.RLock()
		ci, ok := gc.clickInstanceMaps[key]
		gc.mu.RUnlock()
		if ok && ci.ResourcesVersion == resources.Version && ci.Version == cnf.Version {
			continue
		}

		// Build the instance (loads resources) without holding the lock.
		instance, err := setupClickCapt(cnf, resources)
		if err != nil {
			return err
		}

		gc.mu.Lock()
		gc.clickInstanceMaps[key] = &ClickCaptInstance{
			ResourcesVersion: resources.Version,
			Version:          cnf.Version,
			Instance:         instance,
		}
		gc.keyMaps[key] = consts.GoCaptchaTypeClick
		gc.mu.Unlock()
	}
	return nil
}

// UpdateClickShapeInstance .
func (gc *GoCaptcha) UpdateClickShapeInstance(configMaps map[string]config.ClickConfig, resources config.ResourceConfig) error {
	for key, cnf := range configMaps {
		gc.mu.RLock()
		ci, ok := gc.clickShapeInstanceMaps[key]
		gc.mu.RUnlock()
		if ok && ci.ResourcesVersion == resources.Version && ci.Version == cnf.Version {
			continue
		}

		// Build the instance (loads resources) without holding the lock.
		instance, err := setupClickShapeCapt(cnf, resources)
		if err != nil {
			return err
		}

		gc.mu.Lock()
		gc.clickShapeInstanceMaps[key] = &ClickCaptInstance{
			ResourcesVersion: resources.Version,
			Version:          cnf.Version,
			Instance:         instance,
		}
		gc.keyMaps[key] = consts.GoCaptchaTypeClickShape
		gc.mu.Unlock()
	}
	return nil
}

// UpdateSlideInstance .
func (gc *GoCaptcha) UpdateSlideInstance(configMaps map[string]config.SlideConfig, resources config.ResourceConfig) error {
	for key, cnf := range configMaps {
		gc.mu.RLock()
		ci, ok := gc.slideInstanceMaps[key]
		gc.mu.RUnlock()
		if ok && ci.ResourcesVersion == resources.Version && ci.Version == cnf.Version {
			continue
		}

		// Build the instance (loads resources) without holding the lock.
		instance, err := setupSlideCapt(cnf, resources)
		if err != nil {
			return err
		}

		gc.mu.Lock()
		gc.slideInstanceMaps[key] = &SlideCaptInstance{
			ResourcesVersion: resources.Version,
			Version:          cnf.Version,
			Instance:         instance,
		}
		gc.keyMaps[key] = consts.GoCaptchaTypeSlide
		gc.mu.Unlock()
	}
	return nil
}

// UpdateDragInstance .
func (gc *GoCaptcha) UpdateDragInstance(configMaps map[string]config.SlideConfig, resources config.ResourceConfig) error {
	for key, cnf := range configMaps {
		gc.mu.RLock()
		ci, ok := gc.dragInstanceMaps[key]
		gc.mu.RUnlock()
		if ok && ci.ResourcesVersion == resources.Version && ci.Version == cnf.Version {
			continue
		}

		// Build the instance (loads resources) without holding the lock.
		instance, err := setupDragCapt(cnf, resources)
		if err != nil {
			return err
		}

		gc.mu.Lock()
		gc.dragInstanceMaps[key] = &SlideCaptInstance{
			ResourcesVersion: resources.Version,
			Version:          cnf.Version,
			Instance:         instance,
		}
		gc.keyMaps[key] = consts.GoCaptchaTypeDrag
		gc.mu.Unlock()
	}
	return nil
}

// UpdateRotateInstance .
func (gc *GoCaptcha) UpdateRotateInstance(configMaps map[string]config.RotateConfig, resources config.ResourceConfig) error {
	for key, cnf := range configMaps {
		gc.mu.RLock()
		ci, ok := gc.rotateInstanceMaps[key]
		gc.mu.RUnlock()
		if ok && ci.ResourcesVersion == resources.Version && ci.Version == cnf.Version {
			continue
		}

		// Build the instance (loads resources) without holding the lock.
		instance, err := setupRotateCapt(cnf, resources)
		if err != nil {
			return err
		}

		gc.mu.Lock()
		gc.rotateInstanceMaps[key] = &RotateCaptInstance{
			ResourcesVersion: resources.Version,
			Version:          cnf.Version,
			Instance:         instance,
		}
		gc.keyMaps[key] = consts.GoCaptchaTypeRotate
		gc.mu.Unlock()
	}
	return nil
}

// HotSetup .
func (gc *GoCaptcha) HotSetup(dyCnf *config.DynamicCaptchaConfig) error {
	gc.reloadMu.Lock()
	defer gc.reloadMu.Unlock()

	// Read the configuration under reloadMu so that the last reload to run
	// always applies the newest configuration.
	cnf := dyCnf.Get()

	var err error
	err = gc.UpdateClickInstance(cnf.Builder.ClickConfigMaps, cnf.Resources)
	if err != nil {
		return err
	}

	err = gc.UpdateClickShapeInstance(cnf.Builder.ClickShapeConfigMaps, cnf.Resources)
	if err != nil {
		return err
	}

	err = gc.UpdateSlideInstance(cnf.Builder.SlideConfigMaps, cnf.Resources)
	if err != nil {
		return err
	}

	err = gc.UpdateDragInstance(cnf.Builder.DragConfigMaps, cnf.Resources)
	if err != nil {
		return err
	}

	err = gc.UpdateRotateInstance(cnf.Builder.RotateConfigMaps, cnf.Resources)
	if err != nil {
		return err
	}

	return nil
}

// Setup initializes the captcha
func Setup(dyCnf *config.DynamicCaptchaConfig) (*GoCaptcha, error) {
	gc := newGoCaptcha()
	gc.DynamicCnf = dyCnf

	err := gc.HotSetup(dyCnf)
	if err != nil {
		return nil, err
	}

	return gc, nil
}
