package sohacli

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"html"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"

	sohaapi "github.com/opensoha/soha/contracts/gen/go/sohaapi"
)

const (
	sohaWebProviderID   = "soha"
	pkceCallbackTimeout = 5 * time.Minute

	cliCallbackSkyScript = `(function(){var c=document.getElementById("soha-ambient-sky");if(!c)return;var x=c.getContext("2d");if(!x)return;function p(h,f){var s=(h||"").trim().replace("#","");if(s.length===3){s=s[0]+s[0]+s[1]+s[1]+s[2]+s[2];}if(/^[0-9a-fA-F]{6}$/.test(s)){var v=parseInt(s,16);return[(v>>16)&255,(v>>8)&255,v&255];}return f;}var st=getComputedStyle(document.documentElement);var stops=[p(st.getPropertyValue("--soha-sky-c1"),[22,119,255]),p(st.getPropertyValue("--soha-sky-c2"),[64,150,255]),p(st.getPropertyValue("--soha-sky-c3"),[56,189,248])];var px=null,ts=0,rm=window.matchMedia&&window.matchMedia("(prefers-reduced-motion: reduce)").matches;function sz(){var tw=window.innerWidth||1280,th=window.innerHeight||720,sc=200/Math.max(1,tw,th),nw=Math.max(1,Math.round(tw*sc)),nh=Math.max(1,Math.round(th*sc));if(c.width!==nw||c.height!==nh||!px){c.width=nw;c.height=nh;px=x.createImageData(nw,nh);}}function dr(ph){if(!px)return;var w=px.width,h=px.height,d=px.data,un=5.6/Math.max(h,w*0.57),t=ph*0.48,c1=stops[0],c2=stops[1],c3=stops[2];for(var j=0,k=0;j<h;j+=1){var y=(j-h*0.38)*un+t*0.18;for(var i=0;i<w;i+=1,k+=4){var xx=(i-w*0.5)*un-t*0.36,u=xx+0.087*y,v=y-0.087*xx;for(var n=1;n<=5;n+=1){var f=1+0.48*n;u+=(0.53/n)*Math.sin(f*v+t+2*n);v+=(0.51/n)*Math.cos(f*u-0.78*t+n);}var wv=Math.sin(1.45*u+0.55*t)*Math.cos(1.38*v-0.42*t),al=Math.max(0,Math.min(1,0.24+1.05*wv+0.14*Math.sin(2.2*t+xx*1.3))),mx=0.5+0.5*Math.sin(u*0.9-v*0.7+t*0.65),r,g,b;if(mx<0.5){var s=mx*2;r=c1[0]+(c2[0]-c1[0])*s;g=c1[1]+(c2[1]-c1[1])*s;b=c1[2]+(c2[2]-c1[2])*s;}else{var s2=(mx-0.5)*2;r=c2[0]+(c3[0]-c2[0])*s2;g=c2[1]+(c3[1]-c2[1])*s2;b=c2[2]+(c3[2]-c2[2])*s2;}d[k]=r;d[k+1]=g;d[k+2]=b;d[k+3]=255*Math.pow(al,1.3);}}x.putImageData(px,0,0);}sz();dr(0);if(rm)return;var raf=0,ld=0;function tk(now){if(document.hidden){raf=0;ld=0;return;}if(ld===0){ld=now;}else if(now-ld>=28){ts+=Math.min(now-ld,100)/1000;ld=now;dr(ts);}raf=window.requestAnimationFrame(tk);}raf=window.requestAnimationFrame(tk);window.addEventListener("resize",function(){sz();dr(ts);},{passive:true});document.addEventListener("visibilitychange",function(){if(document.hidden){if(raf){window.cancelAnimationFrame(raf);raf=0;}ld=0;}else if(!raf){raf=window.requestAnimationFrame(tk);}});})();`

	cliSohaMarkSVGPaths = `<path d="M52.00 114.55 L200.00 29.10 L348.00 114.55 L264.00 163.05 L264.00 200.00 L230.00 180.37 L230.00 143.42 L280.00 114.55 L200.00 68.36 L120.00 114.55 L170.00 143.42 L170.00 256.58 L120.00 285.45 L200.00 331.64 L280.00 285.45 L230.00 256.58 L264.00 236.95 L314.00 265.82 L314.00 171.13 L348.00 151.50 L348.00 285.45 L200.00 370.90 L52.00 285.45 L136.00 236.95 L136.00 163.05 L86.00 134.18 L86.00 228.87 L52.00 248.50 Z"/><path d="M200.00 180.00 L217.32 190.00 L217.32 210.00 L200.00 220.00 L182.68 210.00 L182.68 190.00 Z"/>`

	cliSohaFaviconDataURI = "data:image/svg+xml,%3Csvg xmlns='http://www.w3.org/2000/svg' viewBox='0 0 400 400'%3E%3Cg fill='%231677ff'%3E%3Cpath d='M52 114.55L200 29.1L348 114.55L264 163.05V200L230 180.37V143.42L280 114.55L200 68.36L120 114.55L170 143.42V256.58L120 285.45L200 331.64L280 285.45L230 256.58L264 236.95L314 265.82V171.13L348 151.5V285.45L200 370.9L52 285.45L136 236.95V163.05L86 134.18V228.87L52 248.5Z'/%3E%3Cpath d='M200 180L217.32 190V210L200 220L182.68 210V190Z'/%3E%3C/g%3E%3C/svg%3E"
)

var cliCallbackSkyScriptHash string

func init() {
	sum := sha256.Sum256([]byte(cliCallbackSkyScript))
	cliCallbackSkyScriptHash = base64.StdEncoding.EncodeToString(sum[:])
}

type cliCallbackPagePrefs struct {
	theme        string
	lang         string
	bg           string
	paper        string
	primary      string
	primaryHover string
	border       string
	ink          string
	text         string
	muted        string
	sky          [3]string
	hasSky       bool
	radius       int
}

func isSixHex(s string) bool {
	if len(s) != 6 {
		return false
	}
	for i := 0; i < 6; i++ {
		c := s[i]
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func parseCLICallbackPagePrefs(r *http.Request) cliCallbackPagePrefs {
	prefs := cliCallbackPagePrefs{lang: "zh-CN"}
	if r == nil {
		return prefs
	}
	q := r.URL.Query()
	switch strings.ToLower(strings.TrimSpace(q.Get("theme"))) {
	case "light":
		prefs.theme = "light"
	case "dark":
		prefs.theme = "dark"
	}
	langParam := strings.ToLower(strings.TrimSpace(q.Get("lang")))
	switch {
	case strings.HasPrefix(langParam, "en"):
		prefs.lang = "en-US"
	case strings.HasPrefix(langParam, "zh"):
		prefs.lang = "zh-CN"
	default:
		accept := strings.ToLower(strings.TrimSpace(r.Header.Get("Accept-Language")))
		if first, _, _ := strings.Cut(accept, ","); strings.HasPrefix(strings.TrimSpace(first), "en") {
			prefs.lang = "en-US"
		}
	}
	pickHex := func(key string) string {
		if v := strings.ToLower(strings.TrimSpace(q.Get(key))); isSixHex(v) {
			return v
		}
		return ""
	}
	prefs.bg = pickHex("bg")
	prefs.paper = pickHex("paper")
	prefs.primary = pickHex("primary")
	prefs.primaryHover = pickHex("ph")
	prefs.border = pickHex("border")
	prefs.ink = pickHex("ink")
	prefs.text = pickHex("text")
	prefs.muted = pickHex("muted")
	if rawSky := strings.TrimSpace(q.Get("sky")); rawSky != "" {
		parts := strings.Split(rawSky, ",")
		if len(parts) == 3 {
			c1, c2, c3 := strings.ToLower(strings.TrimSpace(parts[0])), strings.ToLower(strings.TrimSpace(parts[1])), strings.ToLower(strings.TrimSpace(parts[2]))
			if isSixHex(c1) && isSixHex(c2) && isSixHex(c3) {
				prefs.sky = [3]string{c1, c2, c3}
				prefs.hasSky = true
			}
		}
	}
	if rawRadius := strings.TrimSpace(q.Get("radius")); rawRadius != "" {
		if n, err := strconv.Atoi(rawRadius); err == nil && n >= 4 && n <= 20 {
			prefs.radius = n
		}
	}
	return prefs
}

type pkceFallbackError struct {
	reason string
}

func (e *pkceFallbackError) Error() string { return e.reason }

type cliCallbackPageVariant string

const (
	cliCallbackVariantSuccess   cliCallbackPageVariant = "success"
	cliCallbackVariantCancelled cliCallbackPageVariant = "cancelled"
	cliCallbackVariantAlready   cliCallbackPageVariant = "already"
	cliCallbackVariantInvalid   cliCallbackPageVariant = "invalid"
)

type pkceCallbackOutcome struct {
	code string
	err  string
}

type cliCallbackPageCopy struct {
	title     string
	subtitle  string
	tip       string
	footer    string
	copyright string
	badgeSVG  string
	badgeBg   string
}

func resolveCLICallbackPageCopy(variant cliCallbackPageVariant, lang string) cliCallbackPageCopy {
	const checkSVG = `<svg viewBox="0 0 16 16" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M3.5 8.5l3 3 6-6.5"/></svg>`
	const warnSVG = `<svg viewBox="0 0 16 16" fill="none" stroke="#fff" stroke-width="2.2" stroke-linecap="round" stroke-linejoin="round"><path d="M8 4.2v4.3M8 11.4h.01"/></svg>`

	if lang == "en-US" {
		const footer = "Soha CLI · Device Authorization"
		const copyright = "© 2026 Soha. Designed and built by project contributors."
		switch variant {
		case cliCallbackVariantSuccess:
			return cliCallbackPageCopy{
				title:     "Sign-In Complete",
				subtitle:  "Soha CLI authentication succeeded. You may close this tab and return to your terminal.",
				tip:       "Your terminal is completing the session exchange and saving credentials.",
				footer:    footer,
				copyright: copyright,
				badgeSVG:  checkSVG,
				badgeBg:   "#16805a",
			}
		case cliCallbackVariantCancelled:
			return cliCallbackPageCopy{
				title:     "Sign-In Cancelled",
				subtitle:  "You cancelled this Soha CLI authorization request. You may close this tab and return to your terminal.",
				tip:       "Run soha login in your terminal whenever you are ready to try again.",
				footer:    footer,
				copyright: copyright,
				badgeSVG:  warnSVG,
				badgeBg:   "#ad6400",
			}
		case cliCallbackVariantAlready:
			return cliCallbackPageCopy{
				title:     "Authorization Link Used",
				subtitle:  "This sign-in callback has already been processed. Please close this tab and return to your terminal.",
				tip:       "There is no need to refresh this page.",
				footer:    footer,
				copyright: copyright,
				badgeSVG:  warnSVG,
				badgeBg:   "#ad6400",
			}
		default:
			return cliCallbackPageCopy{
				title:     "Invalid Sign-In Callback",
				subtitle:  "The callback parameters are invalid or expired. Return to your terminal and run soha login again.",
				tip:       "Make sure you opened the link from the most recent login attempt.",
				footer:    footer,
				copyright: copyright,
				badgeSVG:  warnSVG,
				badgeBg:   "#cf304a",
			}
		}
	}

	const footer = "Soha CLI · 设备授权"
	const copyright = "© 2026 Soha 版权所有，由项目贡献者设计与开发。"
	switch variant {
	case cliCallbackVariantSuccess:
		return cliCallbackPageCopy{
			title:     "登录成功",
			subtitle:  "已完成 Soha CLI 安全认证，现在可以关闭此标签页并返回终端。",
			tip:       "终端正在完成会话交换并保存凭据。",
			footer:    footer,
			copyright: copyright,
			badgeSVG:  checkSVG,
			badgeBg:   "#16805a",
		}
	case cliCallbackVariantCancelled:
		return cliCallbackPageCopy{
			title:     "已取消登录",
			subtitle:  "你已取消本次 Soha CLI 授权，可关闭此标签页并返回终端。",
			tip:       "如需登录，请回到终端重新运行 soha login。",
			footer:    footer,
			copyright: copyright,
			badgeSVG:  warnSVG,
			badgeBg:   "#ad6400",
		}
	case cliCallbackVariantAlready:
		return cliCallbackPageCopy{
			title:     "授权链接已使用",
			subtitle:  "此次登录回调已完成处理，请直接关闭此标签页并返回终端。",
			tip:       "无需重复刷新此页面。",
			footer:    footer,
			copyright: copyright,
			badgeSVG:  warnSVG,
			badgeBg:   "#ad6400",
		}
	default:
		return cliCallbackPageCopy{
			title:     "无效的登录回调",
			subtitle:  "回调参数无效或已过期，请返回终端重新运行 soha login。",
			tip:       "请确认打开的是最新一次登录生成的地址。",
			footer:    footer,
			copyright: copyright,
			badgeSVG:  warnSVG,
			badgeBg:   "#cf304a",
		}
	}
}

func renderCLICallbackPage(variant cliCallbackPageVariant, prefs cliCallbackPagePrefs) string {
	copy := resolveCLICallbackPageCopy(variant, prefs.lang)
	dataThemeAttr := ""
	if prefs.theme == "light" || prefs.theme == "dark" {
		dataThemeAttr = ` data-theme="` + prefs.theme + `"`
	}
	var overrideVars strings.Builder
	if prefs.bg != "" {
		overrideVars.WriteString("--soha-bg-wash:#" + prefs.bg + ";")
	}
	if prefs.paper != "" {
		overrideVars.WriteString("--soha-paper:#" + prefs.paper + ";")
	}
	if prefs.primary != "" {
		overrideVars.WriteString("--soha-primary:#" + prefs.primary + ";")
	}
	if prefs.primaryHover != "" {
		overrideVars.WriteString("--soha-primary-hover:#" + prefs.primaryHover + ";")
	}
	if prefs.border != "" {
		overrideVars.WriteString("--soha-border:#" + prefs.border + ";")
	}
	if prefs.ink != "" {
		overrideVars.WriteString("--soha-ink:#" + prefs.ink + ";")
	}
	if prefs.text != "" {
		overrideVars.WriteString("--soha-text:#" + prefs.text + ";")
	}
	if prefs.muted != "" {
		overrideVars.WriteString("--soha-muted:#" + prefs.muted + ";")
	}
	if prefs.hasSky {
		overrideVars.WriteString("--soha-sky-c1:#" + prefs.sky[0] + ";--soha-sky-c2:#" + prefs.sky[1] + ";--soha-sky-c3:#" + prefs.sky[2] + ";")
	}
	if prefs.radius >= 4 && prefs.radius <= 20 {
		cardRadius := int(math.Round(float64(prefs.radius) * 1.15))
		overrideVars.WriteString(fmt.Sprintf("--soha-card-radius:%dpx;", cardRadius))
	}
	overrideCSS := ""
	if overrideVars.Len() > 0 {
		overrideCSS = "\n:root:root { " + overrideVars.String() + " }"
	}
	return fmt.Sprintf(`<!doctype html>
<html lang="%s"%s>
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width,initial-scale=1">
<title>%s · Soha</title>
<link rel="icon" href="%s">
<style>
:root {
  color-scheme: light;
  --soha-bg-wash: #f4f4f4;
  --soha-paper: #ffffff;
  --soha-border: #e5e5e5;
  --soha-hairline: rgba(29, 29, 31, 0.065);
  --soha-ink: #000000;
  --soha-text: #444444;
  --soha-muted: #666666;
  --soha-subtle: #76767d;
  --soha-primary: #1677ff;
  --soha-primary-hover: #4096ff;
  --soha-badge-bg: rgba(22, 119, 255, 0.08);
  --soha-badge-border: rgba(22, 119, 255, 0.18);
  --soha-sky-c1: #1677ff;
  --soha-sky-c2: #4096ff;
  --soha-sky-c3: #38bdf8;
  --soha-login-sky-opacity: 0.56;
  --soha-shadow-float: 0 12px 42px rgba(15, 23, 42, 0.14), 0 1px 4px rgba(15, 23, 42, 0.06);
}
:root[data-theme="dark"] {
  color-scheme: dark;
  --soha-bg-wash: #000000;
  --soha-paper: #0a0a0a;
  --soha-border: #2e2e2e;
  --soha-hairline: rgba(148, 163, 184, 0.10);
  --soha-ink: #ededed;
  --soha-text: #c2cad5;
  --soha-muted: #a0a9b6;
  --soha-subtle: #7c8594;
  --soha-primary: #1668dc;
  --soha-primary-hover: #3c89e8;
  --soha-badge-bg: rgba(22, 119, 255, 0.16);
  --soha-badge-border: rgba(64, 150, 255, 0.28);
  --soha-sky-c1: #1677ff;
  --soha-sky-c2: #4096ff;
  --soha-sky-c3: #38bdf8;
  --soha-login-sky-opacity: 0.48;
  --soha-shadow-float: 0 16px 48px rgba(0, 0, 0, 0.58);
}
@media (prefers-color-scheme: dark) {
  :root:not([data-theme="light"]) {
    color-scheme: dark;
    --soha-bg-wash: #000000;
    --soha-paper: #0a0a0a;
    --soha-border: #2e2e2e;
    --soha-hairline: rgba(148, 163, 184, 0.10);
    --soha-ink: #ededed;
    --soha-text: #c2cad5;
    --soha-muted: #a0a9b6;
    --soha-subtle: #7c8594;
    --soha-primary: #1668dc;
    --soha-primary-hover: #3c89e8;
    --soha-badge-bg: rgba(22, 119, 255, 0.16);
    --soha-badge-border: rgba(64, 150, 255, 0.28);
    --soha-sky-c1: #1677ff;
    --soha-sky-c2: #4096ff;
    --soha-sky-c3: #38bdf8;
    --soha-login-sky-opacity: 0.48;
    --soha-shadow-float: 0 16px 48px rgba(0, 0, 0, 0.58);
  }
}%s
* { box-sizing: border-box; }
html, body { height: 100%%; margin: 0; }
body {
  position: relative;
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  grid-template-rows: minmax(24px, 1fr) auto minmax(24px, 1fr);
  justify-items: center;
  row-gap: 12px;
  min-height: 100dvh;
  padding: 20px clamp(16px, 4vw, 36px);
  overflow: clip;
  isolation: isolate;
  background: var(--soha-bg-wash);
  color: var(--soha-text);
  font-family: -apple-system, BlinkMacSystemFont, "PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Segoe UI", sans-serif;
  -webkit-font-smoothing: antialiased;
}
.soha-ambient-sky {
  position: fixed;
  inset: 0;
  width: 100%%;
  height: 100%%;
  pointer-events: none;
  z-index: 0;
  display: block;
  transform: scale(1.08);
  opacity: var(--soha-login-sky-opacity, 0.56);
  filter: blur(22px) saturate(1.25);
  -webkit-mask-image: radial-gradient(ellipse 92%% 84%% at 50%% 34%%, #000 0%%, rgba(0, 0, 0, 0.82) 56%%, rgba(0, 0, 0, 0.22) 100%%);
  mask-image: radial-gradient(ellipse 92%% 84%% at 50%% 34%%, #000 0%%, rgba(0, 0, 0, 0.82) 56%%, rgba(0, 0, 0, 0.22) 100%%);
}
main {
  position: relative;
  z-index: 1;
  grid-row: 2;
  width: min(100%%, 448px);
}
.card {
  display: grid;
  gap: 18px;
  padding: 32px;
  border-radius: var(--soha-card-radius, 14px);
  border: 1px solid var(--soha-border);
  background: var(--soha-paper);
  box-shadow: var(--soha-shadow-float);
  text-align: center;
}
.brand-row { display: flex; justify-content: center; }
.brand-tile {
  position: relative;
  width: 48px;
  height: 48px;
  border-radius: 12px;
  background: color-mix(in srgb, var(--soha-primary) 10%%, var(--soha-paper));
  border: 1px solid color-mix(in srgb, var(--soha-primary) 22%%, var(--soha-border));
  box-shadow: 0 2px 8px color-mix(in srgb, var(--soha-primary) 12%%, transparent);
  display: flex;
  align-items: center;
  justify-content: center;
}
.brand-mark { width: 30px; height: 30px; display: block; }
.status-badge {
  position: absolute;
  right: -6px;
  bottom: -6px;
  width: 20px;
  height: 20px;
  border-radius: 999px;
  background: %s;
  border: 2px solid var(--soha-paper);
  display: flex;
  align-items: center;
  justify-content: center;
}
.status-badge svg { width: 11px; height: 11px; display: block; }
.heading h1 { margin: 0; font-size: 22px; font-weight: 700; line-height: 1.35; letter-spacing: -0.02em; color: var(--soha-ink); }
.subtitle { margin: 8px 0 0; font-size: 13.5px; line-height: 1.65; color: var(--soha-muted); }
.tip { margin: 0; font-size: 12px; line-height: 1.6; color: var(--soha-subtle); }
.card-footer { margin: 0; padding-top: 12px; border-top: 1px solid var(--soha-hairline); font-size: 12px; color: var(--soha-subtle); }
.copyright { position: relative; z-index: 1; grid-row: 3; align-self: end; width: 100%%; font-size: 12px; line-height: 1.5; color: var(--soha-text); text-align: center; }
</style>
</head>
<body>
<canvas id="soha-ambient-sky" class="soha-ambient-sky is-login" aria-hidden="true"></canvas>
<main>
  <section class="card" aria-labelledby="callback-title">
    <div class="brand-row">
      <div class="brand-tile">
        <svg class="brand-mark" viewBox="0 0 400 400" aria-hidden="true"><g fill="var(--soha-primary, #1677ff)">%s</g></svg>
        <span class="status-badge" aria-hidden="true">%s</span>
      </div>
    </div>
    <header class="heading">
      <h1 id="callback-title">%s</h1>
      <p class="subtitle">%s</p>
    </header>
    <p class="tip">%s</p>
    <footer class="card-footer">%s</footer>
  </section>
</main>
<div class="copyright">%s</div>
<script>%s</script>
</body>
</html>`,
		prefs.lang,
		dataThemeAttr,
		html.EscapeString(copy.title),
		cliSohaFaviconDataURI,
		overrideCSS,
		copy.badgeBg,
		cliSohaMarkSVGPaths,
		copy.badgeSVG,
		html.EscapeString(copy.title),
		html.EscapeString(copy.subtitle),
		html.EscapeString(copy.tip),
		html.EscapeString(copy.footer),
		html.EscapeString(copy.copyright),
		cliCallbackSkyScript,
	)
}

func writeCLICallbackPage(w http.ResponseWriter, r *http.Request, status int, variant cliCallbackPageVariant) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; img-src data:; script-src 'sha256-"+cliCallbackSkyScriptHash+"'; frame-ancestors 'none'")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, renderCLICallbackPage(variant, parseCLICallbackPagePrefs(r)))
}

func rtEnv(rt Runtime, key string) string {
	if rt.lookupEnv != nil {
		return strings.TrimSpace(rt.lookupEnv(key))
	}
	return env(key)
}

func rtGOOS(rt Runtime) string {
	if rt.goos != "" {
		return rt.goos
	}
	return runtime.GOOS
}

func rtInContainer(rt Runtime) bool {
	if rt.isContainer != nil {
		return rt.isContainer()
	}
	if rtEnv(rt, "container") != "" {
		return true
	}
	for _, marker := range []string{"/.dockerenv", "/.containerenv"} {
		if _, err := os.Stat(marker); err == nil {
			return true
		}
	}
	return false
}

func detectBrowserLoginEnvironment(rt Runtime) (bool, string) {
	for _, key := range []string{"SSH_CONNECTION", "SSH_CLIENT", "SSH_TTY"} {
		if rtEnv(rt, key) != "" {
			return false, "SSH session"
		}
	}
	ci := strings.ToLower(rtEnv(rt, "CI"))
	if ci != "" && ci != "false" && ci != "0" {
		return false, "CI environment"
	}
	for _, key := range []string{"GITHUB_ACTIONS", "GITLAB_CI", "JENKINS_URL", "BUILDKITE"} {
		if rtEnv(rt, key) != "" {
			return false, "CI environment"
		}
	}
	if rtInContainer(rt) {
		return false, "container environment"
	}
	if rtGOOS(rt) == "linux" {
		hasDisplay := rtEnv(rt, "DISPLAY") != "" || rtEnv(rt, "WAYLAND_DISPLAY") != ""
		hasWSL := rtEnv(rt, "WSL_DISTRO_NAME") != "" || rtEnv(rt, "WSL_INTEROP") != ""
		if !hasDisplay && !hasWSL {
			return false, "headless Linux environment"
		}
	}
	return true, ""
}

func cliOptionsSupportsMethod(options sohaapi.CLIAuthOptions, method string) bool {
	for _, supported := range options.SupportedMethods {
		if string(supported) == method {
			return true
		}
	}
	return false
}

func loginAuto(ctx context.Context, rt Runtime, client APIClient, store *credentialStorage, o loginOptions) (loginResponse, func() error, error) {
	if o.deviceCode || o.noBrowser {
		return loginWithDevice(ctx, rt, client, store, o)
	}
	var empty loginResponse
	unlock, err := acquireCredentialLock(ctx, rt.ConfigPath, "pending:"+credentialBinding(o.server, o.profile))
	if err != nil {
		return empty, nil, err
	}
	pending, _, cleanup, err := loadPendingLogin(rt, o)
	if err != nil {
		unlock()
		return empty, nil, err
	}
	if pending != nil {
		if !o.restart {
			unlock()
			return loginWithDevice(ctx, rt, client, store, o)
		}
		if err = cancelDeviceLogin(rt, client, *pending); err != nil {
			if pending.ExpiresAt.After(time.Now()) {
				unlock()
				return empty, nil, fmt.Errorf("pending_cancel_unknown: cancellation could not be confirmed; retry before starting another login")
			}
			_, _ = fmt.Fprintln(rt.Err, "The expired request is being discarded locally. Any previously issued session could not be confirmed revoked; review your CLI sessions in the Web profile.")
		}
		if err = cleanup(); err != nil {
			unlock()
			return empty, nil, err
		}
	}
	unlock()

	fallbackDevice := func(reason string, noBrowser bool) (loginResponse, func() error, error) {
		_, _ = fmt.Fprintf(rt.Err, "%s; using 6-digit device-code login.\n", reason)
		deviceOpts := o
		deviceOpts.method = "device"
		deviceOpts.deviceCode = true
		deviceOpts.noBrowser = noBrowser
		return loginWithDevice(ctx, rt, client, store, deviceOpts)
	}

	canBrowser, reason := detectBrowserLoginEnvironment(rt)
	if !canBrowser {
		return fallbackDevice("Detected "+reason, true)
	}
	if err = store.Probe(o.server, o.profile); err != nil {
		return empty, nil, err
	}
	options, err := client.CLIAuthOptions(ctx)
	if err != nil {
		var status *httpStatusError
		if errors.As(err, &status) && (status.StatusCode == 404 || status.StatusCode == 405) {
			return empty, nil, fmt.Errorf("cli_auth_unsupported: this server does not support CLI authentication protocol v2; upgrade the server or import a Key with --with-token if /auth/context is supported")
		}
		return empty, nil, authRequestFailure(err)
	}
	if int(options.ProtocolVersion) != 2 {
		return empty, nil, fmt.Errorf("unsupported_auth_protocol: this CLI requires authentication protocol v2")
	}
	if !options.Enabled && !cliOptionsSupportsMethod(options, "browser_pkce") && !cliOptionsSupportsMethod(options, "device_code") {
		return empty, nil, fmt.Errorf("cli_auth_disabled: this instance does not allow interactive CLI login; use a Key or contact the administrator")
	}
	if o.governedAI && !options.SupportsGovernedAI {
		return empty, nil, fmt.Errorf("governed_ai_unsupported: this server does not support governed AI sessions")
	}
	if !cliOptionsSupportsMethod(options, "browser_pkce") {
		if !cliOptionsSupportsMethod(options, "device_code") {
			return empty, nil, fmt.Errorf("cli_auth_disabled: this instance does not allow interactive CLI login; use a Key or contact the administrator")
		}
		return fallbackDevice("Server does not advertise browser PKCE login", false)
	}
	result, err := loginWithBrowserPKCE(ctx, rt, client, options, o, true)
	var fallbackErr *pkceFallbackError
	if errors.As(err, &fallbackErr) {
		if !cliOptionsSupportsMethod(options, "device_code") {
			return empty, nil, fmt.Errorf("browser_login_failed: %s; device-code fallback is disabled on this server", fallbackErr.reason)
		}
		return fallbackDevice(fallbackErr.reason, true)
	}
	return result, nil, err
}

func loginWithBrowserPKCE(ctx context.Context, rt Runtime, client APIClient, _ sohaapi.CLIAuthOptions, o loginOptions, allowFallback bool) (loginResponse, error) {
	var empty loginResponse
	listen := rt.listenLoopback
	if listen == nil {
		listen = func() (net.Listener, error) {
			return net.Listen("tcp", "127.0.0.1:0")
		}
	}
	listener, err := listen()
	if err != nil {
		if allowFallback {
			return empty, &pkceFallbackError{reason: "Local loopback callback could not be started"}
		}
		return empty, fmt.Errorf("loopback_unavailable: failed to start local callback listener: %w", err)
	}
	tcpAddr, ok := listener.Addr().(*net.TCPAddr)
	if !ok || tcpAddr.Port < 1024 || tcpAddr.Port > 65535 {
		_ = listener.Close()
		if allowFallback {
			return empty, &pkceFallbackError{reason: "Local loopback callback port is outside the valid range"}
		}
		return empty, fmt.Errorf("loopback_unavailable: invalid local callback port")
	}

	callbackTokenBytes := make([]byte, 32)
	if _, err = rand.Read(callbackTokenBytes); err != nil {
		_ = listener.Close()
		return empty, err
	}
	callbackPath := "/callback/" + base64.RawURLEncoding.EncodeToString(callbackTokenBytes)
	redirectURI := fmt.Sprintf("http://127.0.0.1:%d%s", tcpAddr.Port, callbackPath)
	verifier, challenge, err := newDeviceVerifier()
	if err != nil {
		_ = listener.Close()
		return empty, err
	}

	createReq := sohaapi.DesktopAuthAttemptCreateRequest{
		ProviderID:          sohaWebProviderID,
		ClientID:            sohaapi.SohaCli,
		DeviceName:          o.deviceName,
		ClientVersion:       version,
		RedirectURI:         redirectURI,
		CodeChallenge:       challenge,
		CodeChallengeMethod: sohaapi.S256,
	}
	if keys := parseCSVFlags(o.permissionKeys); len(keys) > 0 {
		createReq.PermissionKeys = keys
	}
	if o.governedAI {
		createReq.AccessMode = sohaapi.CredentialAccessModeGatewayOnly
		createReq.GovernedAI = &sohaapi.GovernedAITokenBinding{
			Mode:       "gateway_only",
			AIClientID: strings.TrimSpace(o.aiClientID),
			SkillID:    strings.TrimSpace(o.skillID),
		}
	}
	attempt, err := client.CreateDesktopAuthAttempt(ctx, createReq)
	if err != nil {
		_ = listener.Close()
		return empty, err
	}
	authURL, err := validateDesktopAuthorizationURL(attempt.AuthorizationURL, attempt.AttemptID, o.server, o.allowHTTP)
	if err != nil {
		_ = listener.Close()
		return empty, err
	}

	outcomeCh := make(chan pkceCallbackOutcome, 1)
	var mu sync.Mutex
	handled := false
	mux := http.NewServeMux()
	mux.HandleFunc(callbackPath, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			writeCLICallbackPage(w, r, http.StatusMethodNotAllowed, cliCallbackVariantInvalid)
			return
		}
		mu.Lock()
		if handled {
			mu.Unlock()
			writeCLICallbackPage(w, r, http.StatusOK, cliCallbackVariantAlready)
			return
		}
		query := r.URL.Query()
		if query.Get("attempt") != attempt.AttemptID {
			mu.Unlock()
			writeCLICallbackPage(w, r, http.StatusBadRequest, cliCallbackVariantInvalid)
			return
		}
		callbackErr := strings.TrimSpace(query.Get("error"))
		callbackCode := strings.TrimSpace(query.Get("code"))
		if callbackErr != "" {
			handled = true
			mu.Unlock()
			writeCLICallbackPage(w, r, http.StatusOK, cliCallbackVariantCancelled)
			outcomeCh <- pkceCallbackOutcome{err: callbackErr}
			return
		}
		if callbackCode == "" {
			mu.Unlock()
			writeCLICallbackPage(w, r, http.StatusBadRequest, cliCallbackVariantInvalid)
			return
		}
		handled = true
		mu.Unlock()
		writeCLICallbackPage(w, r, http.StatusOK, cliCallbackVariantSuccess)
		outcomeCh <- pkceCallbackOutcome{code: callbackCode}
	})
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		writeCLICallbackPage(w, r, http.StatusNotFound, cliCallbackVariantInvalid)
	})

	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() {
		_ = server.Serve(listener)
	}()
	shutdownServer := func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
		defer cancel()
		_ = server.Shutdown(shutdownCtx)
	}
	defer shutdownServer()

	human := rt.Out
	if o.json {
		human = rt.Err
	}
	if _, err = fmt.Fprintf(human, "Instance: %s\nOpening browser for Soha Web sign-in...\nIf the browser does not open automatically, visit:\n%s\n", o.server, authURL); err != nil {
		return empty, err
	}
	if o.governedAI {
		if _, err = fmt.Fprintf(human, "Mode: gateway_only (AI client=%s, skill=%s)\n", terminalLabel(o.aiClientID), terminalLabel(o.skillID)); err != nil {
			return empty, err
		}
	}
	if err = openDeviceBrowser(ctx, rt, authURL); err != nil {
		if allowFallback {
			shutdownServer()
			return empty, &pkceFallbackError{reason: "Could not open local browser"}
		}
		_, _ = fmt.Fprintln(rt.Err, "The browser could not be opened automatically. Open the URL above in a browser on this machine.")
	}
	_, _ = fmt.Fprintln(rt.Err, "Waiting for browser confirmation; Ctrl+C cancels this request.")

	deadline := time.Now().Add(pkceCallbackTimeout)
	if !attempt.ExpiresAt.IsZero() && attempt.ExpiresAt.Before(deadline) {
		deadline = attempt.ExpiresAt
	}
	waitCtx, cancelWait := context.WithDeadline(ctx, deadline)
	defer cancelWait()

	var outcome pkceCallbackOutcome
	select {
	case outcome = <-outcomeCh:
	case <-waitCtx.Done():
		if errors.Is(ctx.Err(), context.Canceled) {
			return empty, context.Canceled
		}
		return empty, &authenticationError{Code: "desktop_auth_attempt_expired", Message: "The browser login attempt expired; start a new login", cause: waitCtx.Err()}
	}
	if outcome.err != "" {
		return empty, &authenticationError{Code: "access_denied", Message: "The browser login request was denied"}
	}
	return client.ExchangeDesktopAuthAttempt(ctx, attempt.AttemptID, sohaapi.DesktopAuthAttemptExchangeRequest{
		Code:         outcome.code,
		CodeVerifier: verifier,
	})
}

func validateDesktopAuthorizationURL(rawURL, attemptID, serverURL string, allowHTTP bool) (string, error) {
	parsed, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || parsed.Scheme == "" || parsed.Host == "" {
		return "", fmt.Errorf("invalid_authorization_uri: server returned an invalid browser login URL")
	}
	base, err := url.Parse(serverURL)
	if err != nil || base.Scheme == "" || base.Host == "" {
		return "", fmt.Errorf("invalid_server_url: invalid configured server URL")
	}
	expectedSuffix := "/api/v1/auth/desktop/attempts/" + url.PathEscape(attemptID) + "/start"
	if !sameServerURL(parsed.Scheme+"://"+parsed.Host, base.Scheme+"://"+base.Host) {
		return "", fmt.Errorf("server_mismatch: browser login link does not match this server origin")
	}
	if !strings.HasSuffix(parsed.Path, expectedSuffix) || parsed.RawQuery != "" || parsed.Fragment != "" || parsed.User != nil {
		return "", fmt.Errorf("invalid_authorization_uri: server returned an unexpected browser login path")
	}
	// Preserve any deployment subpath configured on serverURL if the backend omitted it.
	if basePath := strings.TrimRight(base.Path, "/"); basePath != "" && parsed.Path == expectedSuffix {
		parsed.Path = basePath + expectedSuffix
	}
	if _, err = validateLoginServer(parsed.String(), allowHTTP); err != nil {
		return "", err
	}
	return parsed.String(), nil
}
