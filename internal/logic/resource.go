/**
 * @Author Awen
 * @Date 2025/04/04
 * @Email wengaolng@gmail.com
 **/

package logic

import (
	"context"
	"errors"
	"fmt"
	"github.com/golang/freetype"
	"io"
	"io/fs"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"

	"github.com/wenlng/go-captcha-service/internal/cache"
	"github.com/wenlng/go-captcha-service/internal/common"
	"github.com/wenlng/go-captcha-service/internal/config"
	"github.com/wenlng/go-captcha-service/internal/helper"
	"github.com/wenlng/go-captcha-service/internal/pkg/gocaptcha"
	"go.uber.org/zap"
)

// ResourceLogic .
type ResourceLogic struct {
	svcCtx *common.SvcContext

	cacheMgr   *cache.CacheManager
	dynamicCfg *config.DynamicConfig
	logger     *zap.Logger
	captcha    *gocaptcha.GoCaptcha
}

// NewResourceLogic .
func NewResourceLogic(svcCtx *common.SvcContext) *ResourceLogic {
	return &ResourceLogic{
		svcCtx:     svcCtx,
		cacheMgr:   svcCtx.CacheMgr,
		dynamicCfg: svcCtx.DynamicConfig,
		logger:     svcCtx.Logger,
		captcha:    svcCtx.Captcha,
	}
}

// ErrUnsupportedResourceType is returned by SaveResource when an uploaded
// file is not an allowed image (.png, .jpg, .jpeg) or font (.ttf, .otf).
var ErrUnsupportedResourceType = errors.New("unsupported resource file type")

// SaveResource .
func (cl *ResourceLogic) SaveResource(ctx context.Context, dirname string, files []*multipart.FileHeader) (ret, allDone bool, err error) {
	resourcePath := helper.GetResourceDirAbsPath()
	dirPath := filepath.Join(resourcePath, dirname)

	if !helper.IsSubPath(dirPath, resourcePath) {
		return false, false, fmt.Errorf("invalid dirpath")
	}

	// Validate every file before writing anything, so a rejected upload
	// leaves no partial state behind.
	for _, fileHeader := range files {
		if err = checkUploadFile(fileHeader); err != nil {
			return false, false, err
		}
	}

	err = helper.EnsureDir(dirPath)
	if err != nil {
		return false, false, err
	}

	var hasSkipFileSave bool
	for _, fileHeader := range files {
		filename := filepath.Base(fileHeader.Filename)
		dstPath := filepath.Join(dirPath, filename)
		if dstPath == dirPath || !helper.IsSubPath(dstPath, dirPath) {
			return false, false, fmt.Errorf("invalid filename")
		}

		saved, err := saveUploadFile(fileHeader, dstPath)
		if err != nil {
			return false, false, err
		}
		if !saved {
			hasSkipFileSave = true
		}
	}

	if hasSkipFileSave {
		return true, false, fmt.Errorf("some files failed to be uploaded. check if they already exist")
	}

	return true, true, nil
}

// saveUploadFile writes the uploaded file to dstPath. The destination is
// created exclusively: if it already exists nothing is written and saved is
// false. A partially written file is removed on error.
func saveUploadFile(fileHeader *multipart.FileHeader, dstPath string) (saved bool, err error) {
	src, err := fileHeader.Open()
	if err != nil {
		return false, fmt.Errorf("failed to open file %s: %v", fileHeader.Filename, err)
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0644)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			return false, nil
		}
		return false, fmt.Errorf("failed to create file %s: %v", filepath.Base(dstPath), err)
	}

	_, err = io.Copy(dst, src)
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		_ = os.Remove(dstPath)
		return false, fmt.Errorf("failed to save file %s: %v", filepath.Base(dstPath), err)
	}
	return true, nil
}

// checkUploadFile accepts only PNG/JPEG images within the configured
// dimension limits and TrueType/OpenType fonts. The extension and the
// file content must agree.
func checkUploadFile(fileHeader *multipart.FileHeader) error {
	f, err := fileHeader.Open()
	if err != nil {
		return fmt.Errorf("failed to open file %s: %v", fileHeader.Filename, err)
	}
	defer f.Close()

	head := make([]byte, 512)
	n, err := io.ReadFull(f, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return fmt.Errorf("failed to read file %s: %v", fileHeader.Filename, err)
	}
	head = head[:n]

	ext := strings.ToLower(filepath.Ext(fileHeader.Filename))
	switch ext {
	case ".png", ".jpg", ".jpeg":
		want := "image/jpeg"
		if ext == ".png" {
			want = "image/png"
		}
		if http.DetectContentType(head) != want {
			return fmt.Errorf("%w: %s content does not match its extension", ErrUnsupportedResourceType, fileHeader.Filename)
		}
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		if err = helper.CheckImageConfig(f); err != nil {
			return fmt.Errorf("%w: %s: %v", ErrUnsupportedResourceType, fileHeader.Filename, err)
		}
		return nil
	case ".ttf", ".otf":
		if !isFontData(head) {
			return fmt.Errorf("%w: %s is not a TrueType font", ErrUnsupportedResourceType, fileHeader.Filename)
		}
		// Parse the whole font with the same parser the captcha builder
		// uses, so a truncated or corrupt font is rejected now rather than
		// breaking a later configuration reload.
		if _, err = f.Seek(0, io.SeekStart); err != nil {
			return err
		}
		data, err := io.ReadAll(f)
		if err != nil {
			return fmt.Errorf("failed to read file %s: %v", fileHeader.Filename, err)
		}
		if _, err = freetype.ParseFont(data); err != nil {
			return fmt.Errorf("%w: %s is not a valid TrueType font", ErrUnsupportedResourceType, fileHeader.Filename)
		}
		return nil
	default:
		return fmt.Errorf("%w: %s", ErrUnsupportedResourceType, fileHeader.Filename)
	}
}

// isFontData reports whether b starts with a TrueType sfnt version tag.
// OpenType fonts with CFF outlines ("OTTO") are rejected: the captcha font
// loader (freetype.ParseFont) only reads TrueType outlines.
func isFontData(b []byte) bool {
	if len(b) < 4 {
		return false
	}
	switch string(b[:4]) {
	case "\x00\x01\x00\x00", "true":
		return true
	}
	return false
}

// GetResourceList .
func (cl *ResourceLogic) GetResourceList(ctx context.Context, path string) ([]string, error) {
	resourcePath := helper.GetResourceDirAbsPath()
	target := filepath.Join(resourcePath, path)

	if !helper.IsSubPath(target, resourcePath) {
		return nil, fmt.Errorf("invalid filepath")
	}

	fileList, err := helper.TraverseDir(target, resourcePath)
	if err != nil {
		return nil, nil
	}

	return fileList, nil
}

// DelResource .
func (cl *ResourceLogic) DelResource(ctx context.Context, path string) (ret bool, err error) {
	target, err := helper.ResourceFilePath("", path)
	if err != nil {
		return false, fmt.Errorf("invalid filepath")
	}

	if helper.FileExists(target) {
		err = helper.DeleteFile(target)
		if err != nil {
			cl.logger.Error("failed to delete resource, err: ", zap.Error(err))
			return false, err
		}
	} else {
		return false, nil
	}

	return true, nil
}
