// Package kit is the app's component library: Beautiful-UI-flavoured
// primitives and chat pieces built on MyGo's native ui package.
package kit

import (
	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	// mark is a filled logo: brand paths are drawn as their own silhouette,
	// where the Lucide stroke style would hollow them out.
)

func mark(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="currentColor" stroke="none"><path d="` + body + `"/></svg>`))
}

func icon(body string) *ui.SVG {
	return ui.MustParseSVG([]byte(`<svg xmlns="http://www.w3.org/2000/svg" width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">` + body + `</svg>`))
}

// The icon set, drawn in the Lucide style so it inherits text color and size.
// ClaudeMark is the orange the Claude logo carries; it stays readable on
// both surfaces where a gray silhouette would turn into a gear.
var ClaudeMark = s.Hex("#d97757")

var (
	Usage             = icon(`<path d="M12 8l4 4-4 4-4-4z" fill="currentColor" stroke="none"/>`)
	Hook              = icon(`<circle cx="17" cy="4" r="2"/><path d="M17 6v9a6 6 0 0 1-12 0v-3l4 3"/>`)
	Plus              = icon(`<path d="M12 5v14M5 12h14"/>`)
	Minus             = icon(`<path d="M5 12h14"/>`)
	ArrowUp           = icon(`<path d="M12 19V5M6 11l6-6 6 6"/>`)
	ArrowDown         = icon(`<path d="M12 5v14M6 13l6 6 6-6"/>`)
	Upload            = icon(`<path d="M12 15V3m-4 4 4-4 4 4M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3"/>`)
	Download          = icon(`<path d="M12 3v12m-4-4 4 4 4-4M4 16v3a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2v-3"/>`)
	ArrowLeft         = icon(`<path d="M19 12H5M11 18l-6-6 6-6"/>`)
	ArrowRight        = icon(`<path d="M5 12h14M13 6l6 6-6 6"/>`)
	ArrowUpRight      = icon(`<path d="M7 17L17 7M9 7h8v8"/>`)
	ChevronDown       = icon(`<path d="M6 9l6 6 6-6"/>`)
	ChevronUp         = icon(`<path d="M6 15l6-6 6 6"/>`)
	ChevronLeft       = icon(`<path d="M15 6l-6 6 6 6"/>`)
	ChevronRight      = icon(`<path d="M9 6l6 6-6 6"/>`)
	ChevronsLeftRight = icon(`<path d="M8 7l-5 5 5 5M16 7l5 5-5 5"/>`)
	More              = icon(`<circle cx="5" cy="12" r="1"/><circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/>`)
	Search            = icon(`<circle cx="11" cy="11" r="7"/><path d="M20 20l-3.5-3.5"/>`)
	Filter            = icon(`<path d="M3 5h18l-7 8v6l-4 2v-8z"/>`)
	Folder            = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/>`)
	FolderPlus        = icon(`<path d="M3 7a2 2 0 0 1 2-2h4l2 2h6a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2z"/><path d="M12 11v5M9.5 13.5h5"/>`)
	Chat              = icon(`<path d="M20 15a2 2 0 0 1-2 2H9l-5 3V6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2z"/>`)
	Monitor           = icon(`<rect x="2.5" y="4" width="19" height="12" rx="2"/><path d="M9 20h6M12 16v4"/>`)
	CPU               = icon(`<rect x="6" y="6" width="12" height="12" rx="2"/><path d="M9 2v3M15 2v3M9 19v3M15 19v3M2 9h3M2 15h3M19 9h3M19 15h3"/>`)
	Terminal          = icon(`<rect x="2.5" y="4" width="19" height="16" rx="2.5"/><path d="M7 9l3 3-3 3M12.5 15H17"/>`)
	GitBranch         = icon(`<circle cx="6" cy="6" r="2.5"/><circle cx="6" cy="18" r="2.5"/><circle cx="18" cy="8" r="2.5"/><path d="M6 8.5v7M18 10.5c0 4-4 3.5-7 4.5"/>`)
	FileText          = icon(`<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5M9 13h6M9 17h4"/>`)
	Copy              = icon(`<rect x="9" y="9" width="12" height="12" rx="2"/><path d="M15 5.5A2.5 2.5 0 0 0 12.5 3h-7A2.5 2.5 0 0 0 3 5.5v7A2.5 2.5 0 0 0 5.5 15"/>`)
	Grid              = icon(`<rect x="3" y="3" width="7" height="7" rx="1.6"/><rect x="14" y="3" width="7" height="7" rx="1.6"/><rect x="3" y="14" width="7" height="7" rx="1.6"/><rect x="14" y="14" width="7" height="7" rx="1.6"/>`)
	Columns           = icon(`<rect x="3" y="3.5" width="18" height="17" rx="2"/><path d="M12 3.5v17"/>`)
	Sliders           = icon(`<path d="M4 7h9M17 7h3M4 17h3M11 17h9"/><circle cx="15" cy="7" r="2"/><circle cx="9" cy="17" r="2"/>`)
	PanelLeft         = icon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M9.5 4v16"/>`)
	PanelRight        = icon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M14.5 4v16"/>`)
	Paperclip         = icon(`<path d="M20 11.5l-8.2 8.2a5 5 0 0 1-7.1-7.1l8.5-8.5a3.4 3.4 0 0 1 4.8 4.8l-8.4 8.4a1.8 1.8 0 0 1-2.5-2.5l7.6-7.6"/>`)
	Mic               = icon(`<rect x="9" y="2.5" width="6" height="11" rx="3"/><path d="M5.5 11a6.5 6.5 0 0 0 13 0M12 17.5V21M9 21h6"/>`)
	Check             = icon(`<path d="M4.5 12.5l5 5L20 6.5"/>`)
	Save              = icon(`<path d="M19 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h11l5 5v11a2 2 0 0 1-2 2z"/><path d="M17 21v-8H7v8M7 3v5h8"/>`)
	X                 = icon(`<path d="M6 6l12 12M18 6L6 18"/>`)
	Stop              = icon(`<rect x="7" y="7" width="10" height="10" rx="2" fill="currentColor" stroke="none"/>`)
	// The engines are marked by their own logos, filled rather than
	// stroked so they read at the size of a list row.
	Codex         = mark(`M22.2819 9.8211a5.9847 5.9847 0 0 0-.5157-4.9108 6.0462 6.0462 0 0 0-6.5098-2.9A6.0651 6.0651 0 0 0 4.9807 4.1818a5.9847 5.9847 0 0 0-3.9977 2.9 6.0462 6.0462 0 0 0 .7427 7.0966 5.98 5.98 0 0 0 .511 4.9107 6.051 6.051 0 0 0 6.5146 2.9001A5.9847 5.9847 0 0 0 13.2599 24a6.0557 6.0557 0 0 0 5.7718-4.2058 5.9894 5.9894 0 0 0 3.9977-2.9001 6.0557 6.0557 0 0 0-.7475-7.0729zm-9.022 12.6081a4.4755 4.4755 0 0 1-2.8764-1.0408l.1419-.0804 4.7783-2.7582a.7948.7948 0 0 0 .3927-.6813v-6.7369l2.02 1.1686a.071.071 0 0 1 .038.052v5.5826a4.504 4.504 0 0 1-4.4945 4.4944zm-9.6607-4.1254a4.4708 4.4708 0 0 1-.5346-3.0137l.142.0852 4.783 2.7582a.7712.7712 0 0 0 .7806 0l5.8428-3.3685v2.3324a.0804.0804 0 0 1-.0332.0615L9.74 19.9502a4.4992 4.4992 0 0 1-6.1408-1.6464zM2.3408 7.8956a4.485 4.485 0 0 1 2.3655-1.9728V11.6a.7664.7664 0 0 0 .3879.6765l5.8144 3.3543-2.0201 1.1685a.0757.0757 0 0 1-.071 0l-4.8303-2.7865A4.504 4.504 0 0 1 2.3408 7.872zm16.5963 3.8558L13.1038 8.364 15.1192 7.2a.0757.0757 0 0 1 .071 0l4.8303 2.7913a4.4944 4.4944 0 0 1-.6765 8.1042v-5.6772a.79.79 0 0 0-.407-.667zm2.0107-3.0231l-.142-.0852-4.7735-2.7818a.7759.7759 0 0 0-.7854 0L9.409 9.2297V6.8974a.0662.0662 0 0 1 .0284-.0615l4.8303-2.7866a4.4992 4.4992 0 0 1 6.6802 4.66zM8.3065 12.863l-2.02-1.1638a.0804.0804 0 0 1-.038-.0567V6.0742a4.4992 4.4992 0 0 1 7.3757-3.4537l-.142.0805L8.704 5.459a.7948.7948 0 0 0-.3927.6813zm1.0976-2.3654l2.602-1.4998 2.6069 1.4998v2.9994l-2.5974 1.4997-2.6067-1.4997Z`)
	DeepSeek      = icon(`<path d="M2 10c2-4 7-5 11-2l3 2c1-3 3-5 6-5l-1 4 2 2-5 1c-1 5-5 8-10 6a10 10 0 0 1-6-8Z"/><path d="M4 13c4 2 7 2 10-1M7 10h.1"/>`)
	Claude        = mark(`m4.7144 15.9555 4.7174-2.6471.079-.2307-.079-.1275h-.2307l-.7893-.0486-2.6956-.0729-2.3375-.0971-2.2646-.1214-.5707-.1215-.5343-.7042.0546-.3522.4797-.3218.686.0608 1.5179.1032 2.2767.1578 1.6514.0972 2.4468.255h.3886l.0546-.1579-.1336-.0971-.1032-.0972L6.973 9.8356l-2.55-1.6879-1.3356-.9714-.7225-.4918-.3643-.4614-.1578-1.0078.6557-.7225.8803.0607.2246.0607.8925.686 1.9064 1.4754 2.4893 1.8336.3643.3035.1457-.1032.0182-.0728-.164-.2733-1.3539-2.4467-1.445-2.4893-.6435-1.032-.17-.6194c-.0607-.255-.1032-.4674-.1032-.7285L6.287.1335 6.6997 0l.9957.1336.419.3642.6192 1.4147 1.0018 2.2282 1.5543 3.0296.4553.8985.2429.8318.091.255h.1579v-.1457l.1275-1.706.2368-2.0947.2307-2.6957.0789-.7589.3764-.9107.7468-.4918.5828.2793.4797.686-.0668.4433-.2853 1.8517-.5586 2.9021-.3643 1.9429h.2125l.2429-.2429.9835-1.3053 1.6514-2.0643.7286-.8196.85-.9046.5464-.4311h1.0321l.759 1.1293-.34 1.1657-1.0625 1.3478-.8804 1.1414-1.2628 1.7-.7893 1.36.0729.1093.1882-.0183 2.8535-.607 1.5421-.2794 1.8396-.3157.8318.3886.091.3946-.3278.8075-1.967.4857-2.3072.4614-3.4364.8136-.0425.0304.0486.0607 1.5482.1457.6618.0364h1.621l3.0175.2247.7892.522.4736.6376-.079.4857-1.2142.6193-1.6393-.3886-3.825-.9107-1.3113-.3279h-.1822v.1093l1.0929 1.0686 2.0035 1.8092 2.5075 2.3314.1275.5768-.3218.4554-.34-.0486-2.2039-1.6575-.85-.7468-1.9246-1.621h-.1275v.17l.4432.6496 2.3436 3.5214.1214 1.0807-.17.3521-.6071.2125-.6679-.1214-1.3721-1.9246L14.38 17.959l-1.1414-1.9428-.1397.079-.674 7.2552-.3156.3703-.7286.2793-.6071-.4614-.3218-.7468.3218-1.4753.3886-1.9246.3157-1.53.2853-1.9004.17-.6314-.0121-.0425-.1397.0182-1.4328 1.9672-2.1796 2.9446-1.7243 1.8456-.4128.164-.7164-.3704.0667-.6618.4008-.5889 2.386-3.0357 1.4389-1.882.929-1.0868-.0062-.1579h-.0546l-6.3385 4.1164-1.1293.1457-.4857-.4554.0608-.7467.2307-.2429 1.9064-1.3114Z`)
	Agent         = icon(`<rect x="4" y="8" width="16" height="11" rx="3"/><path d="M12 4v4"/><circle cx="8.5" cy="13" r="1"/><circle cx="15.5" cy="13" r="1"/><path d="M9.5 16.5h5"/>`)
	Sparkle       = icon(`<path d="M12 3l1.9 5.1L19 10l-5.1 1.9L12 17l-1.9-5.1L5 10l5.1-1.9z"/><path d="M18.5 15.5l.8 2.2 2.2.8-2.2.8-.8 2.2-.8-2.2-2.2-.8 2.2-.8z"/>`)
	Clock         = icon(`<circle cx="12" cy="12" r="9"/><path d="M12 7.5V12l3 2"/>`)
	Archive       = icon(`<rect x="3" y="4" width="18" height="4" rx="1.5"/><path d="M4.5 8v10a2 2 0 0 0 2 2h11a2 2 0 0 0 2-2V8M10 12h4"/>`)
	Settings      = icon(`<circle cx="12" cy="12" r="3"/><path d="M19.4 15a1.7 1.7 0 0 0 .3 1.9l.1.1a2 2 0 1 1-2.8 2.8l-.1-.1a1.7 1.7 0 0 0-2.9 1.2V21a2 2 0 1 1-4 0v-.1A1.7 1.7 0 0 0 7 19.4l-.1.1a2 2 0 1 1-2.8-2.8l.1-.1A1.7 1.7 0 0 0 3 15H3a2 2 0 1 1 0-4h.1A1.7 1.7 0 0 0 4.6 7l-.1-.1a2 2 0 1 1 2.8-2.8l.1.1A1.7 1.7 0 0 0 10 3V3a2 2 0 1 1 4 0v.1a1.7 1.7 0 0 0 2.9 1.2l.1-.1a2 2 0 1 1 2.8 2.8l-.1.1A1.7 1.7 0 0 0 21 11h0a2 2 0 1 1 0 4z"/>`)
	Pin           = icon(`<path d="M9 3h6l-1 6 4 4H6l4-4z"/><path d="M12 13v8"/>`)
	Globe         = icon(`<circle cx="12" cy="12" r="9"/><path d="M3 12h18M12 3c2.7 2.6 2.7 15.4 0 18M12 3c-2.7 2.6-2.7 15.4 0 18"/>`)
	Code          = icon(`<path d="M9 8l-4 4 4 4M15 8l4 4-4 4"/>`)
	Circle        = icon(`<circle cx="12" cy="12" r="8.6"/>`)
	CircleDot     = icon(`<circle cx="12" cy="12" r="9"/><circle cx="12" cy="12" r="2.5" fill="currentColor" stroke="none"/>`)
	Book          = icon(`<path d="M4 5.5A2.5 2.5 0 0 1 6.5 3H20v15H6.5A2.5 2.5 0 0 0 4 20.5z"/><path d="M4 20.5A2.5 2.5 0 0 1 6.5 18H20v3H6.5"/>`)
	Command       = icon(`<path d="M9 6a3 3 0 1 0-3 3h12a3 3 0 1 0-3-3v12a3 3 0 1 0 3-3H6a3 3 0 1 0 3 3z"/>`)
	Corner        = icon(`<path d="M9 10l-5 5 5 5"/><path d="M4 15h9a7 7 0 0 0 7-7V4"/>`)
	Undo          = icon(`<path d="M9 14l-5-5 5-5"/><path d="M4 9h10a5.5 5.5 0 0 1 0 11h-4"/>`)
	Refresh       = icon(`<path d="M3 11a9 9 0 0 1 15-6l3 3M21 13a9 9 0 0 1-15 6l-3-3"/><path d="M21 4v4h-4M3 20v-4h4"/>`)
	Alert         = icon(`<path d="M12 3l9 16H3z"/><path d="M12 9v5M12 17.2v.1"/>`)
	Calendar      = icon(`<rect x="3" y="5" width="18" height="16" rx="2"/><path d="M8 3v4M16 3v4M3 10h18"/>`)
	PlainText     = icon(`<path d="M5 6h14M5 12h14M5 18h9"/>`)
	Wrench        = icon(`<path d="M14.5 6a3.5 3.5 0 0 0 4.5 4.5L11 18.5a2.5 2.5 0 0 1-3.5-3.5z"/><path d="M14.5 6l3-3 3.5 3.5-3 3"/>`)
	Layers        = icon(`<path d="M12 3l9 5-9 5-9-5z"/><path d="M3 13l9 5 9-5"/>`)
	Files         = icon(`<path d="M15 2H8.5A2.5 2.5 0 0 0 6 4.5V17a2 2 0 0 0 2 2h8a2 2 0 0 0 2-2V5.5z"/><path d="M15 2v4h3.5"/><path d="M4 7v12.5A2.5 2.5 0 0 0 6.5 22H16"/>`)
	FolderOpen    = icon(`<path d="M6 14l1.5-2.9A2 2 0 0 1 9.24 10H20a2 2 0 0 1 1.94 2.5l-1.54 6a2 2 0 0 1-1.95 1.5H4a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h3.9a2 2 0 0 1 1.69.9l.81 1.2a2 2 0 0 0 1.67.9H18a2 2 0 0 1 2 2v2"/>`)
	FolderClosed  = icon(`<path d="M4 20h16a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/><path d="M2 10h20"/>`)
	FileCode      = icon(`<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/><path d="M10 12.5l-1.5 2L10 16.5M14 12.5l1.5 2L14 16.5"/>`)
	FileData      = icon(`<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/><path d="M10.5 12.5c-1 0-1 .8-1 1.4s-1.3.6-1.3 1.1 1.3.6 1.3 1.1 0 1.4 1 1.4M13.5 12.5c1 0 1 .8 1 1.4s1.3.6 1.3 1.1-1.3.6-1.3 1.1 0 1.4-1 1.4"/>`)
	FilePlus      = icon(`<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h6"/><path d="M14 3v5h5v3.5"/><path d="M17.5 14v6M14.5 17h6"/>`)
	CollapseAll   = icon(`<path d="M6 14l6-5 6 5M6 20l6-5 6 5"/>`)
	FileImage     = icon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><circle cx="8.5" cy="9.5" r="1.6"/><path d="M21 16.5l-4.8-4.8-3.7 3.7-2-2L3 20"/>`)
	FileConfig    = icon(`<path d="M14 3H7a2 2 0 0 0-2 2v14a2 2 0 0 0 2 2h10a2 2 0 0 0 2-2V8z"/><path d="M14 3v5h5"/><circle cx="12" cy="14" r="2"/><path d="M12 10.8v1.2M12 16v1.2M9.2 12.4l1 .6M13.8 15l1 .6M14.8 12.4l-1 .6M10.2 15l-1 .6"/>`)
	GitCommit     = icon(`<circle cx="12" cy="12" r="3.5"/><path d="M3 12h5.5M15.5 12H21"/>`)
	GitCompare    = icon(`<circle cx="6" cy="6" r="2.5"/><circle cx="18" cy="18" r="2.5"/><path d="M6 8.5v4A2.5 2.5 0 0 0 8.5 15H15"/>`)
	Trash         = icon(`<path d="M4 7h16M9.5 7V5.5A1.5 1.5 0 0 1 11 4h2a1.5 1.5 0 0 1 1.5 1.5V7"/><path d="M6.5 7l.9 11.6A2 2 0 0 0 9.4 20.5h5.2a2 2 0 0 0 2-1.9L17.5 7"/>`)
	Maximize      = icon(`<path d="M4 9.5V4h5.5M20 14.5V20h-5.5M20 9.5V4h-5.5M4 14.5V20h5.5"/>`)
	Rows          = icon(`<rect x="3" y="4" width="18" height="16" rx="2.5"/><path d="M3 13.5h18"/>`)
	Sun           = icon(`<circle cx="12" cy="12" r="4.2"/><path d="M12 2.5v2.2M12 19.3v2.2M4.6 4.6l1.6 1.6M17.8 17.8l1.6 1.6M2.5 12h2.2M19.3 12h2.2M4.6 19.4l1.6-1.6M17.8 6.2l1.6-1.6"/>`)
	Moon          = icon(`<path d="M20 14.5A8.5 8.5 0 0 1 9.5 4a8.5 8.5 0 1 0 10.5 10.5z"/>`)
	CircleHalf    = icon(`<circle cx="12" cy="12" r="8.6"/><path d="M12 3.4v17.2"/><path d="M12 3.4a8.6 8.6 0 0 1 0 17.2z" fill="currentColor" stroke="none"/>`)
	CaseSensitive = icon(`<path d="M3 18l4.5-11L12 18M4.4 14.5h6.2"/><path d="M21 18v-5.5a2.8 2.8 0 0 0-5.3-1.2"/><path d="M21 15h-3.2a2.8 2.8 0 0 0 0 3H21z"/>`)
)
