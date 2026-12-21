package gifpage

import (
	"github.com/egoist/mygo/transfer"

	"sookit/internal/ui/kit"
)

// handleDroppedFiles warns that the gif page accepts link text, not local
// files; it never mutates the URL with a filesystem path.
func (p *Page) handleDroppedFiles(files []string) {
	_ = files
	p.alertText.Set("仅支持拖入链接文本，不支持本地文件")
	p.alertTone.Set(kit.ToneWarn)
}

// handleDroppedText fills the gif URL field with a dragged link or
// single-line text, leaving validation to the normal parse path.
func (p *Page) handleDroppedText(drop transfer.Drop) {
	link := kit.DroppedText(drop)
	if link == "" {
		p.alertText.Set("拖入的内容不是有效链接，请拖入推文链接文本")
		p.alertTone.Set(kit.ToneWarn)
		return
	}
	p.url.Set(link)
	p.alertText.Set("")
	p.alertTone.Set(kit.ToneInfo)
}
