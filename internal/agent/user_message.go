package agent

import (
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"my-codex/internal/codex"
	"my-codex/internal/design"
	"my-codex/internal/kit"

	"github.com/egoist/mygo/ui"
)

type userMessage struct {
	text        string
	replies     []codex.UserReply
	attachments []messageAttachment
}

type messageAttachment struct {
	path, url, name string
	image           bool
}

func presentUserMessage(it *codex.Item) userMessage {
	text, files := splitAttachmentPreamble(it.Text)
	msg := userMessage{text: strings.TrimSpace(text), replies: it.Replies}
	if replies := parseAsyncReply(msg.text); len(replies) != 0 {
		for _, reply := range replies {
			msg.replies = append(msg.replies, codex.UserReply{Question: formQuestionTitle(reply.Question), Answer: reply.Answer})
		}
		msg.text = ""
	} else if quote, answer, ok := strings.Cut(msg.text, "\n\n"); ok && strings.TrimSpace(answer) != "" {
		if question, quoted := strings.CutPrefix(quote, "> "); quoted && !strings.Contains(question, "\n") {
			msg.replies = append(msg.replies, codex.UserReply{Question: formQuestionTitle(question), Answer: strings.TrimSpace(answer)})
			msg.text = ""
		}
	}

	// Structured images are authoritative. Keep the bridge's file path as
	// a fallback for an image URL, but show each attachment only once.
	imageIndex := 0
	for _, part := range it.Inputs {
		if part.Type != "image" && part.Type != "localImage" {
			continue
		}
		attachment := messageAttachment{path: part.Path, url: part.URL, image: true, name: part.Name}
		for imageIndex < len(files) && !files[imageIndex].image {
			imageIndex++
		}
		if imageIndex < len(files) {
			fallback := files[imageIndex]
			if attachment.path == "" {
				attachment.path = fallback.path
			}
			if attachment.name == "" {
				attachment.name = fallback.name
			}
			files[imageIndex].path = ""
			imageIndex++
		}
		msg.attachments = append(msg.attachments, attachment)
	}
	for _, file := range files {
		if file.path != "" {
			msg.attachments = append(msg.attachments, file)
		}
	}
	return msg
}

func formQuestionTitle(question string) string {
	if strings.HasPrefix(question, "[request:human:") {
		_, remainder, ok := strings.Cut(question, "] [form:")
		if ok {
			if _, title, ok := strings.Cut(remainder, "]"); ok {
				return strings.TrimSpace(title)
			}
		}
	}
	return question
}

func splitAttachmentPreamble(text string) (string, []messageAttachment) {
	preamble, ok := strings.CutPrefix(strings.TrimSpace(text), "# Files mentioned by the user:")
	if !ok {
		return text, nil
	}
	meta, body, ok := strings.Cut(preamble, "\n## My request:\n")
	if !ok {
		return text, nil
	}
	var files []messageAttachment
	for _, line := range strings.Split(meta, "\n") {
		if name, path, ok := strings.Cut(strings.TrimPrefix(line, "## "), ": "); strings.HasPrefix(line, "## ") && ok && filepath.IsAbs(path) {
			files = append(files, messageAttachment{name: name, path: strings.TrimSpace(path)})
		} else if len(files) > 0 && strings.TrimSpace(line) == "Image attachment: true" {
			files[len(files)-1].image = true
		}
	}
	if len(files) == 0 {
		return text, nil
	}
	return body, files
}

type imageLoad struct {
	path, url string
	result    atomic.Pointer[messageBitmap]
}

type messageBitmap struct{ bitmap *ui.Bitmap }

func (a *App) userAttachment(c *ui.Context, attachment messageAttachment, index int) {
	if !attachment.image {
		kit.QuietButton(c, attachment.name, func() { a.openFileTab(attachment.path, 0) })
		return
	}
	cell := ui.Column(c).Key(index).Size(92, 68).Shrink(0)
	load := ui.Local(cell, "message-image", func() *imageLoad { return nil })
	if *load == nil || (*load).path != attachment.path || (*load).url != attachment.url {
		job := &imageLoad{path: attachment.path, url: attachment.url}
		*load = job
		services := c.Services()
		go func() {
			job.result.Store(&messageBitmap{bitmap: loadMessageBitmap(job.path, job.url)})
			services.Invalidate()
		}()
	}
	cell.Children(func() {
		if result := (*load).result.Load(); result != nil && result.bitmap != nil {
			imageThumbnail(c, result.bitmap, 92, 68, "消息图片")
		} else {
			label := "正在读取图片…"
			if result != nil {
				label = "图片不可用"
			}
			ui.Column(c).Fill().Gap(4).Center().Radius(design.RadiusControl).
				Background(design.Inset).Children(func() {
				ui.Icon(c, kit.Layers).FontSize(12).TextColor(design.Ink3)
				ui.Text(c, label).FontSize(11).TextColor(design.Muted)
			})
		}
	})
}

func loadMessageBitmap(path, imageURL string) *ui.Bitmap {
	if header, encoded, ok := strings.Cut(imageURL, ","); ok &&
		strings.HasPrefix(header, "data:image/") && strings.HasSuffix(header, ";base64") &&
		len(encoded) <= base64.StdEncoding.EncodedLen(maxImageFile) {
		if data, err := base64.StdEncoding.DecodeString(encoded); err == nil {
			if bitmap, err := ui.DecodeBitmapScaled(data, 512); err == nil {
				return bitmap
			}
		}
	}
	if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() && info.Size() <= maxImageFile {
		if data, err := os.ReadFile(path); err == nil && len(data) <= maxImageFile {
			bitmap, _ := ui.DecodeBitmapScaled(data, 512)
			return bitmap
		}
	}
	return nil
}

func (a *App) addFormReply(s *Session, turnID string, reqID int64, replies []codex.UserReply) {
	if s == nil || len(replies) == 0 {
		return
	}
	a.upsert(s, &codex.Item{
		ID: fmt.Sprintf("form-reply:%d", reqID), TurnID: turnID,
		Kind: codex.KindUserMessage, Complete: true, Replies: replies,
	})
	s.list.ScrollToEnd()
}

func formReplyValue(value any) string {
	switch v := value.(type) {
	case []string:
		return strings.Join(v, "、")
	case bool:
		if v {
			return "是"
		}
		return "否"
	default:
		return fmt.Sprint(value)
	}
}
