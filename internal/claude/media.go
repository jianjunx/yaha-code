package claude

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Content blocks a tool result can carry. Text is joined as before; an image
// has no place in the page, which draws no pictures, so it is written to a
// file and named in the text: the model already saw it, and whoever reads the
// conversation can open it.
var imageExt = map[string]string{
	"image/png":  ".png",
	"image/jpeg": ".jpg",
	"image/gif":  ".gif",
	"image/webp": ".webp",
}

type imagePart struct {
	Source struct {
		Type      string `json:"type"`
		MediaType string `json:"media_type"`
		Data      string `json:"data"`
	} `json:"source"`
}

// toolOutput is the text a tool result contributes to its item.
func toolOutput(raw json.RawMessage) string {
	if len(raw) == 0 {
		return ""
	}
	var plain string
	if json.Unmarshal(raw, &plain) == nil {
		return plain
	}
	var parts []json.RawMessage
	if json.Unmarshal(raw, &parts) != nil {
		return string(raw)
	}
	var b strings.Builder
	for _, part := range parts {
		var head struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(part, &head) != nil {
			continue
		}
		switch head.Type {
		case "text":
			b.WriteString(head.Text)
		case "image":
			var img imagePart
			if json.Unmarshal(part, &img) != nil {
				continue
			}
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			path, err := saveImage(img.Source.MediaType, img.Source.Data)
			if err != nil {
				b.WriteString("（图片结果未能保存：" + err.Error() + "）")
				continue
			}
			fmt.Fprintf(&b, "（图片已保存：%s）", path)
		}
	}
	return b.String()
}

// saveImage writes a base64 image result under the app's own folder, named by
// its content so the same picture is not written twice.
func saveImage(mediaType, data string) (string, error) {
	ext, ok := imageExt[mediaType]
	if !ok {
		return "", fmt.Errorf("不支持的图片类型 %q", mediaType)
	}
	raw, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return "", err
	}
	conf, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	dir := filepath.Join(conf, "yaha-code", "images")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	sum := sha256.Sum256(raw)
	name := fmt.Sprintf("%x%s", sum[:12], ext)
	path := filepath.Join(dir, name)
	if _, err := os.Stat(path); err == nil {
		return path, nil
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		return "", err
	}
	return path, nil
}
