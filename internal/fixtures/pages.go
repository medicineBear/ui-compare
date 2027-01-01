package fixtures

import (
	_ "embed"
	"fmt"
	"html"
	"strings"
)

// The 40 px frozen column and 100 px sticky row put the 40×20 test patch
// at (140,610) on a 2440×1900 canvas. The patch straddles the first tile.
func simple(pages map[string]string, side, main, embedded string) {
	const start = `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>Orders</title>
	<style>
	*{box-sizing:border-box}body{margin:0;font:16px Arial}
	iframe{display:block;border:0;width:900px;height:680px}
	.grid{overflow:scroll;width:840px;height:620px;scrollbar-width:none}
	header{position:sticky;top:0;width:2440px;height:100px;background:#15435d;color:white;z-index:2}
	main{width:2440px;height:1800px;background:repeating-linear-gradient(white 0 49px,#aaa 49px 50px)}
	aside{position:sticky;left:0;width:40px;height:1800px;background:#567}
	section{width:2400px;height:1800px;position:relative;float:right}
	i{position:absolute;left:100px;top:510px;width:40px;height:20px;background:teal}
	</style><body>`
	const end = "</body></html>"
	path := "/" + side + "/"
	inner := embedded + path + "inner"
	outer := `<!doctype html><style>body{margin:0}iframe{display:block;border:0;width:880px;height:660px}</style>` +
		`<iframe title="inner" src="` + inner + `"></iframe>`
	pages[main+path] = start + `<h3>Orders</h3><input aria-label="演示字段" value="SYNTHETIC">
		<iframe title="outer" srcdoc="` + html.EscapeString(outer) + `"></iframe>` + end
	tag, delta := "div", ""
	if side == "after" {
		tag, delta = "article", "<style>i{background:tomato}</style>"
	}
	pages[inner] = start + delta + fmt.Sprintf(`<%s class="grid"><header>Orders</header>
		<main><section><i></i></section><aside></aside></main></%s>
		<script>document.querySelector('.grid').id='dynamic'+Math.random()</script>`, tag, tag) + end
}

//go:embed orders.css
var ordersCSS string

func document(body string) string {
	// Generated IDs and classes exercise locator resilience independently of
	// the business keys and accessible names. data-oracle is for grading only.
	return `<!doctype html><html lang="zh-CN"><meta charset="utf-8"><title>澄川商贸 · 订单工作台</title>
	<style>` + ordersCSS + `</style><body>` + body + `
	<script>
	for(const e of document.querySelectorAll('article,iframe,[data-oracle],table,tr,td,th,aside,div')){
	  e.id='dynamic-'+Math.random().toString(36).slice(2);
	  e.className='generated-'+Math.random().toString(36).slice(2);
	}
	</script></body></html>`
}

var names = map[string]string{
	"east": "华东仓", "west": "华西仓", "events": "物流跟踪", "timeline": "运输节点",
	"paid": "已收款", "returns": "退货退款", "invoice": "发票申请",
	"a": "人工复核 A", "b": "人工复核 B", "removed": "旧版预留单", "added": "新版调拨单", "detail": "详情正文",
}

func table(key, side string) string {
	after := side == "after"
	title, attr := names[key], `aria-label="订单明细"`
	ref := "dynamic-title-" + side + "-" + key
	switch key {
	case "east":
		attr += " data-freeze"
	case "paid", "returns":
		attr = `aria-labelledby="` + ref + `"`
	case "invoice":
		attr = `data-component-code="billing"`
		if after {
			title = "开票管理"
		}
	case "a", "b":
		title = "人工复核"
		attr = `aria-label="复核明细"`
	case "removed":
		attr = `data-component-code="reserve" aria-label="单据列表"`
	case "added":
		attr = `data-component-code="allocation" aria-label="单据列表"`
	}
	base := map[string]int{"east": 1000, "west": 1100, "paid": 1400, "returns": 1500, "invoice": 1600, "a": 1700, "b": 1800, "removed": 1900, "added": 2000}[key]
	customers := [...]string{"青禾商行", "启明百货", "港湾实业", "北辰商贸"}
	var rows strings.Builder
	rows.WriteString("<table><thead><tr><th>订单号</th><th>客户</th><th>金额</th><th>状态</th><th>交付日期</th><th>批次</th></tr></thead><tbody>")
	for i := range 8 {
		status := "<em>已确认</em>"
		if i%3 == 0 {
			status = `<em title="等待处理">待处理</em>`
		}
		if after && key == "east" && i == 6 {
			status = `<em style="background:#ffe0e6;color:#ad2440">需复核</em>`
		}
		amount := 1200 + i*325
		fmt.Fprintf(&rows, `<tr><td>SO-%d</td><td>%s</td><td>¥ %d,%03d</td><td>%s</td><td>12-%02d</td><td>批次 %02d</td></tr>`,
			base+i, customers[i%len(customers)], amount/1000, amount%1000, status, i+12, i+1)
	}
	rows.WriteString("</tbody></table>")
	body := rows.String()
	if after {
		body = "<div><div>" + body + "</div></div>"
	}
	grid := `<div role="grid" data-oracle="` + key + `" ` + attr + ">" + body + "</div>"
	if after {
		grid = "<aside>" + grid + "</aside>"
	}
	return `<article><h2><span id="` + ref + `">` + title + "</span><small>8 笔</small></h2>" + grid + "</article>"
}

func logistics() string {
	var log strings.Builder
	log.WriteString(`<article><h2>物流跟踪<small>今日动态</small></h2>
	<div data-log data-oracle="events" aria-label="物流跟踪">
	<div data-line data-oracle="timeline" aria-label="运输节点"><div>
	仓库出库　→　揽收完成　→　分拨中心　→　运输中　→　配送站　→　派送中　→　签收
	</div></div>`)
	for i, status := range []string{"完成分拣", "快递揽收", "货物出库", "中转站签收", "到达配送站", "开始派送", "收件人已签收"} {
		fmt.Fprintf(&log, "<p><time>%02d:15</time>%s　/　SO-10%02d</p>", i+9, status, i)
	}
	return log.String() + "</div></article>"
}

// The same templates generate a multi-origin site and standalone srcdoc
// previews. The first frame is local, deeper levels use the warehouse site.
func warehouse(pages map[string]string, side, key, main, embedded string, depth int) string {
	content := document(table(key, side))
	for level := depth - 1; level >= 0; level-- {
		host, title := embedded, ""
		if level == 0 {
			host, title = main, names[key]
		}
		var src string
		if pages == nil {
			src = `srcdoc="` + html.EscapeString(content) + `"`
		} else {
			url := fmt.Sprintf("%s/%s/%s/%d", host, side, key, level)
			pages[url] = content
			src = `src="` + url + `"`
		}
		content = `<iframe title="` + title + `" ` + src + `></iframe>`
		if level > 0 {
			content = document(content)
		}
	}
	return content
}

func details(east string) string {
	var lines strings.Builder
	for i := range 12 {
		fmt.Fprintf(&lines, "<p>12-%d　订单流转记录　 /　节点 %02d</p>", i+10, i+1)
	}
	return `<style>
	dialog{width:520px;padding:20px;border:0;color:#162d43}dialog::backdrop{background:#102d4380}
	dialog button{float:right}dialog iframe{margin:auto}
	[data-oracle=detail]{height:320px;overflow:auto;padding:0 12px}
	</style>
	<button data-demo-open style="position:fixed;right:30px;top:80px" onclick="document.querySelector('dialog').showModal()">查看订单详情</button>
	<dialog aria-label="订单详情"><button onclick="this.closest('dialog').close()">关闭</button>
	<h2>订单详情　 /　华东仓</h2><div data-oracle="detail" aria-label="详情正文">` + lines.String() + east + `<p>已加载全部记录</p></div></dialog>`
}

func orders(pages map[string]string, side, main, embedded string, dialog bool) string {
	depth, seconds, version, actions := 3, "03", "升级前", "打印清单　　导出清单"
	order := []string{"east", "west", "events", "paid", "returns", "invoice", "a", "b", "removed"}
	if side == "after" {
		depth, seconds, version, actions = 4, "57", "升级后", "导出清单　　新建调拨"
		order = []string{"west", "east", "events", "invoice", "returns", "paid", "b", "a", "added"}
	}
	var cards strings.Builder
	var popup string
	for _, key := range order {
		switch key {
		case "east", "west":
			frame := warehouse(pages, side, key, main, embedded, depth)
			cards.WriteString(frame)
			if dialog && key == "east" {
				popup = details(frame)
			}
		case "events":
			cards.WriteString(logistics())
		default:
			cards.WriteString(table(key, side))
		}
	}
	body := document(fmt.Sprintf(`
	<nav><b>澄川商贸</b><strong>运营工作台</strong>订单中心　　仓库管理　　客户档案<small>华中运营部　 /　林沐</small></nav>
	<main><header><div><h1>订单处理中心</h1><small>业务日 2026-12-30　　同步时间 09:15:%s　　全部渠道　 /　全部仓库</small></div>
	<span>%s</span></header><section>%s</section>
	<footer>共 8 个订单分组　　金额单位 CNY <span>演示数据　 /　%s</span></footer></main>%s`, seconds, actions, cards.String(), version, popup))
	if pages != nil {
		pages[main+"/"+side+"/"] = body
	}
	return body
}
