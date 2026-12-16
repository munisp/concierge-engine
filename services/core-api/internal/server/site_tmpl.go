package server

// Phase 31: site template v2 — the premium marketing surface. Sticky glass
// nav, full-bleed hero (tenant media image with gradient overlay, theme
// gradient fallback), stats strip, 16:9 image service cards (monogram
// tile fallback), how-it-works, the dark platform-features band with the
// inline booking widget, consented review quotes, area pills, FAQ, CTA
// band and the sticky mobile CTA. All chrome strings come from siteDict;
// layout never depends on theme tokens (Phase 30 contract holds).
//
// Phase 75 (template v3): full art-direction token system (ink/muted/
// surface/raised/accent/on-accent/hairline/radius + type pairing + motion
// level), fluid display type (clamp), curated font pairing via
// preconnected Google Fonts with font-display:swap, four hero variants
// (fullbleed | split | video | typographic), fleet showcase, editorial
// story block, trusted-by marquee, landing FAQ with FAQPage JSON-LD,
// CSS-first scroll reveal + hero parallax (IntersectionObserver,
// prefers-reduced-motion honored), and responsive srcset imagery from
// the curated stock library with tenant-media overrides per slot.

import "html/template"

var siteTmpl = template.Must(template.New("site").Parse(`<!doctype html>
<html lang="{{.Lang}}">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>{{.Title}}</title>
<meta name="description" content="{{.Description}}">
<link rel="canonical" href="{{.Canonical}}">
{{range .HrefLangs}}<link rel="alternate" hreflang="{{.Lang}}" href="{{.URL}}">
{{end}}{{if .Verification}}<meta name="google-site-verification" content="{{.Verification}}">{{end}}
<meta property="og:type" content="website">
<meta property="og:title" content="{{.Title}}">
<meta property="og:description" content="{{.Description}}">
<meta property="og:url" content="{{.Canonical}}">
{{if .OGImage}}<meta property="og:image" content="{{.OGImage}}">
<meta name="twitter:card" content="summary_large_image">
<meta name="twitter:image" content="{{.OGImage}}">{{else}}<meta name="twitter:card" content="summary">{{end}}
{{if .FontsURL}}<link rel="preconnect" href="https://fonts.googleapis.com">
<link rel="preconnect" href="https://fonts.gstatic.com" crossorigin>
<link rel="stylesheet" href="{{.FontsURL}}">{{end}}
<script type="application/ld+json">{{.JSONLD}}</script>
<style>
:root{--ink:#0e1626;--accent:#c9a227;--muted:#5b6672;--bg:#faf9f6;--radius:8px;--font-main:Georgia,'Times New Roman',serif;
--ink-muted:var(--muted);--surface:#faf9f6;--surface-raised:#fff;--on-accent:var(--ink);--hairline:#e3ddc9;--font-body:system-ui,-apple-system,sans-serif}
{{.ThemeCSS}}
*{box-sizing:border-box}
html{scroll-behavior:smooth}
body{font-family:var(--font-body);margin:0;color:var(--ink);background:var(--surface);-webkit-font-smoothing:antialiased}
h1,h2,.brand-h,.display{font-family:var(--font-main)}
.eyebrow{font-family:var(--font-body);font-size:.78rem;letter-spacing:.22em;text-transform:uppercase;color:var(--accent);margin:0 0 14px;font-weight:600}
.announce{background:var(--accent);color:var(--on-accent);text-align:center;padding:9px 16px;font-size:.92rem;letter-spacing:.01em}
.nav{position:sticky;top:0;z-index:60;display:flex;align-items:center;justify-content:space-between;gap:16px;padding:14px 28px;background:color-mix(in srgb,var(--ink) 88%,transparent);backdrop-filter:blur(12px);-webkit-backdrop-filter:blur(12px);color:#fff}
.nav .brand{font-family:var(--font-main);font-size:1.25rem;letter-spacing:.08em;color:#fff;text-decoration:none}
.nav .links{display:flex;gap:22px;align-items:center}
.nav .links a{color:rgba(255,255,255,.82);text-decoration:none;font-size:.9rem}
.nav .links a:hover{color:#fff}
.nav .cta{background:var(--accent);color:var(--on-accent);padding:10px 22px;border-radius:var(--radius);text-decoration:none;font-weight:600;font-size:.9rem;white-space:nowrap}
.nav .cta:hover{filter:brightness(1.1)}
@media (max-width:760px){.nav .links{display:none}}
/* ---------------- heroes ---------------- */
.hero{position:relative;background:linear-gradient(160deg,var(--ink) 0%,color-mix(in srgb,var(--ink) 72%,white) 130%);color:#fff;text-align:center;overflow:hidden}
.hero .hero-bg{position:absolute;inset:0;width:100%;height:112%;object-fit:cover;opacity:.55;will-change:transform}
.hero::after{content:"";position:absolute;inset:0;background:linear-gradient(180deg,color-mix(in srgb,var(--ink) 55%,transparent) 0%,color-mix(in srgb,var(--ink) 82%,transparent) 78%,var(--ink) 100%)}
.hero .hero-inner{position:relative;z-index:1;padding:clamp(72px,12vh,120px) 24px clamp(60px,10vh,100px);max-width:900px;margin:0 auto}
.hero .brand{font-size:clamp(2.5rem,5.6vw,4.3rem);letter-spacing:-.015em;line-height:1.06;margin:0 0 16px;font-weight:500}
.hero .tag{margin:0 auto;opacity:.9;font-size:clamp(1.02rem,1.4vw,1.18rem);max-width:640px;line-height:1.6}
.hero .eyebrow{color:var(--accent)}
.hero-split .hero{display:grid;grid-template-columns:1.05fr .95fr;text-align:left;background:var(--ink)}
.hero-split .hero-inner{padding:clamp(64px,10vh,110px) 40px;max-width:620px;margin:0}
.hero-split .hero .cta-row{justify-content:flex-start}
.hero-split .hero .tag{margin:0}
.hero-split .hero-media{position:relative;min-height:420px;overflow:hidden}
.hero-split .hero-media img{position:absolute;inset:0;width:100%;height:100%;object-fit:cover}
.hero-split .hero::after{display:none}
@media (max-width:860px){.hero-split .hero{grid-template-columns:1fr}.hero-split .hero-media{min-height:260px}}
.hero-typographic .hero{background:var(--surface);color:var(--ink)}
.hero-typographic .hero::after{display:none}
.hero-typographic .hero-inner{max-width:1040px}
.hero-typographic .hero .brand{font-size:clamp(2.8rem,7vw,5.6rem);max-width:14em;margin-left:auto;margin-right:auto}
.hero-typographic .hero .tag{color:var(--ink-muted)}
.hero-typographic .hero .rating{color:var(--accent);background:transparent;border-color:var(--hairline)}
.hero-typographic .rule{height:1px;background:var(--hairline);max-width:1040px;margin:0 auto}
.hero-video .hero-bg{height:100%}
.rating{display:inline-block;margin-top:22px;padding:7px 18px;border:1px solid var(--accent);border-radius:999px;color:var(--accent);font-size:.9rem;background:color-mix(in srgb,var(--ink) 55%,transparent)}
.cta-row{margin-top:34px;display:flex;gap:14px;justify-content:center;flex-wrap:wrap}
.btn{display:inline-block;padding:15px 36px;border-radius:var(--radius);font-weight:600;text-decoration:none;font-size:1.02rem;transition:transform .18s ease,box-shadow .18s ease,filter .18s ease}
.btn-primary{background:var(--accent);color:var(--on-accent)}
.btn-primary:hover{filter:brightness(1.08);transform:translateY(-1px);box-shadow:0 10px 26px color-mix(in srgb,var(--accent) 40%,transparent)}
.btn-ghost{border:1px solid rgba(255,255,255,.55);color:#fff}
.btn-ghost:hover{border-color:#fff}
.hero-typographic .btn-ghost{border-color:var(--ink);color:var(--ink)}
.hero-typographic .btn-ghost:hover{background:var(--ink);color:var(--surface)}
main{max-width:1080px;margin:0 auto;padding:0 20px 120px}
.trust{display:flex;gap:10px;flex-wrap:wrap;justify-content:center;margin:-22px 0 40px;position:relative;z-index:2}
.trust span{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:999px;padding:9px 18px;font-size:.82rem;color:var(--ink-muted);box-shadow:0 2px 10px rgba(14,22,38,.06)}
.stats{display:flex;justify-content:center;margin:0 0 48px;border:1px solid var(--hairline);border-radius:var(--radius);background:var(--surface-raised);overflow:hidden}
.stats div{flex:1;padding:24px 12px;text-align:center}
.stats div+div{border-left:1px solid var(--hairline)}
.stats .v{font-family:var(--font-main);font-size:2rem;color:var(--ink)}
.stats .l{font-size:.78rem;color:var(--ink-muted);letter-spacing:.08em;text-transform:uppercase;margin-top:2px}
h2{font-size:1.05rem;letter-spacing:.14em;text-transform:uppercase;color:var(--ink);margin:64px 0 22px;display:flex;align-items:center;gap:14px;font-family:var(--font-body);font-weight:600}
h2::after{content:"";flex:1;height:1px;background:var(--hairline)}
.cards{display:grid;grid-template-columns:1fr 1fr;gap:22px;list-style:none;padding:0}
.cards li{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);overflow:hidden;transition:transform .2s ease,box-shadow .2s ease}
.cards li:hover{transform:translateY(-4px);box-shadow:0 18px 40px rgba(14,22,38,.14)}
.card-top{background:linear-gradient(135deg,color-mix(in srgb,var(--ink) 85%,white),var(--ink));color:var(--accent);font-family:var(--font-main);font-size:2rem;display:flex;align-items:center;justify-content:center;aspect-ratio:16/9;letter-spacing:.1em;overflow:hidden}
.card-top img{width:100%;height:100%;object-fit:cover;display:block;transition:transform .4s ease}
.cards li:hover .card-top img{transform:scale(1.04)}
.card-body{padding:18px}
.card-body .nm{font-family:var(--font-main);font-size:1.25rem;margin:0 0 6px}
.card-body .ds{font-size:.9rem;color:var(--ink-muted);margin:0 0 14px;display:-webkit-box;-webkit-line-clamp:2;-webkit-box-orient:vertical;overflow:hidden;line-height:1.55}
.card-foot{display:flex;justify-content:space-between;align-items:center}
.card-foot .pr{color:var(--ink-muted);font-size:.9rem}
.card-foot a{color:var(--ink);font-weight:600;text-decoration:none;border-bottom:2px solid var(--accent)}
.guide{line-height:1.8;color:var(--ink-muted);font-size:1.06rem;max-width:760px}
/* ---------------- fleet showcase ---------------- */
.fleet{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:20px;list-style:none;padding:0}
.fleet li{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);overflow:hidden;transition:transform .2s ease,box-shadow .2s ease}
.fleet li:hover{transform:translateY(-4px);box-shadow:0 18px 40px rgba(14,22,38,.14)}
.fleet .fl-img{aspect-ratio:4/3;overflow:hidden;background:linear-gradient(135deg,color-mix(in srgb,var(--ink) 85%,white),var(--ink))}
.fleet .fl-img img{width:100%;height:100%;object-fit:cover;display:block;transition:transform .4s ease}
.fleet li:hover .fl-img img{transform:scale(1.05)}
.fleet .fl-body{padding:16px 18px}
.fleet .fl-class{font-size:.72rem;letter-spacing:.18em;text-transform:uppercase;color:var(--accent);font-weight:600;margin:0 0 6px}
.fleet .fl-name{font-family:var(--font-main);font-size:1.2rem;margin:0 0 4px}
.fleet .fl-blurb{font-size:.88rem;color:var(--ink-muted);line-height:1.55;margin:0}
/* ---------------- story block ---------------- */
.story{display:grid;grid-template-columns:1fr 1fr;gap:44px;align-items:center;margin:8px 0}
.story .story-copy .st-t{font-family:var(--font-main);font-size:clamp(1.8rem,3vw,2.6rem);line-height:1.15;margin:0 0 16px;font-weight:500}
.story .story-copy .st-b{color:var(--ink-muted);line-height:1.8;font-size:1.02rem;margin:0}
.story .story-img{border-radius:var(--radius);overflow:hidden;aspect-ratio:4/3}
.story .story-img img{width:100%;height:100%;object-fit:cover;display:block}
@media (max-width:760px){.story{grid-template-columns:1fr}}
/* ---------------- trusted-by marquee ---------------- */
.marquee{overflow:hidden;border-top:1px solid var(--hairline);border-bottom:1px solid var(--hairline);padding:18px 0;margin:56px 0 8px;position:relative;-webkit-mask-image:linear-gradient(90deg,transparent,#000 12%,#000 88%,transparent);mask-image:linear-gradient(90deg,transparent,#000 12%,#000 88%,transparent)}
.marquee-inner{display:flex;gap:56px;width:max-content;animation:marquee 32s linear infinite}
.marquee-inner span{font-family:var(--font-main);font-size:1.15rem;letter-spacing:.06em;color:var(--ink-muted);white-space:nowrap}
@keyframes marquee{from{transform:translateX(0)}to{transform:translateX(-50%)}}
/* ---------------- steps / band / reviews ---------------- */
.steps{display:grid;grid-template-columns:repeat(3,1fr);gap:18px;list-style:none;padding:0}
.steps li{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);padding:24px 20px}
.steps .n{display:inline-flex;width:34px;height:34px;border-radius:50%;background:var(--ink);color:var(--accent);align-items:center;justify-content:center;font-weight:700;margin-bottom:12px}
.steps .st{font-weight:600;margin:0 0 6px;font-size:1.02rem}
.steps .sb{font-size:.88rem;color:var(--ink-muted);line-height:1.55;margin:0}
.band-wrap{max-width:1080px;margin:0 auto;padding:0 20px}
.band{background:linear-gradient(165deg,var(--ink),color-mix(in srgb,var(--ink) 88%,black));color:#fff;border-radius:calc(var(--radius) + 6px);padding:56px 44px;margin-top:8px}
.band h2{color:#fff;margin-top:0}
.band h2::after{background:rgba(255,255,255,.18)}
.band .feats{display:grid;grid-template-columns:repeat(auto-fit,minmax(200px,1fr));gap:22px;margin:26px 0 34px}
.band .feat{background:rgba(255,255,255,.06);border:1px solid rgba(255,255,255,.12);border-radius:var(--radius);padding:20px;transition:background .2s ease}
.band .feat:hover{background:rgba(255,255,255,.1)}
.band .feat .ic{color:var(--accent);display:block;margin-bottom:10px}
.band .feat .ft{font-weight:600;font-size:.98rem;margin:0 0 6px}
.band .feat .fb{font-size:.85rem;color:rgba(255,255,255,.72);line-height:1.55;margin:0}
.band .widget{background:var(--surface-raised);border-radius:var(--radius);overflow:hidden;max-width:520px;margin:0 auto}
.band .widget-cap{font-size:.8rem;letter-spacing:.08em;text-transform:uppercase;color:rgba(255,255,255,.6);text-align:center;margin:0 0 14px}
.reviews{display:grid;grid-auto-flow:column;grid-auto-columns:minmax(280px,340px);gap:18px;list-style:none;padding:0 0 12px;overflow-x:auto;scroll-snap-type:x mandatory;scrollbar-width:thin}
.reviews li{background:var(--surface-raised);border:1px solid var(--hairline);border-radius:var(--radius);padding:24px;scroll-snap-align:start}
.reviews .stars{color:var(--accent);letter-spacing:.15em;margin-bottom:10px}
.reviews .rt{font-family:var(--font-main);font-size:1.05rem;line-height:1.65;color:var(--ink);margin:0 0 12px}
.reviews .ra{font-size:.8rem;color:var(--ink-muted)}
.areas{list-style:none;padding:0;display:flex;flex-wrap:wrap;gap:10px}
.areas li a{display:block;background:var(--surface-raised);border:1px solid var(--hairline);border-radius:999px;padding:10px 20px;color:var(--ink);text-decoration:none;font-size:.9rem;transition:border-color .15s ease}
.areas li a:hover{border-color:var(--accent)}
.faq dl{margin:0}
.faq dt{font-family:var(--font-main);font-weight:600;margin-top:18px;font-size:1.14rem}
.faq dd{margin:6px 0 0;color:var(--ink-muted);line-height:1.65;font-size:.94rem}
ul.plist{list-style:none;padding:0}
ul.plist li{padding:12px 0;border-bottom:1px solid var(--hairline)}
.cta-band{background:var(--accent);color:var(--on-accent);text-align:center;padding:72px 24px;margin-top:80px}
.cta-band .t{font-family:var(--font-main);font-size:clamp(1.9rem,3.4vw,2.6rem);margin:0 0 10px;font-weight:500}
.cta-band .b{margin:0 0 28px;opacity:.85}
.cta-band .btn{background:var(--ink);color:#fff}
.sticky{position:fixed;bottom:0;left:0;right:0;background:var(--ink);padding:12px 20px;display:flex;gap:10px;justify-content:center;z-index:50}
.sticky .btn{padding:12px 24px;font-size:.95rem}
footer{text-align:center;color:var(--ink-muted);font-size:.85rem;padding:40px 24px 112px}
footer a{color:var(--ink-muted)}
.gallery{display:grid;grid-template-columns:repeat(auto-fit,minmax(240px,1fr));gap:12px;list-style:none;padding:0;margin:0 0 8px}
.gallery img{width:100%;aspect-ratio:4/3;object-fit:cover;border-radius:var(--radius);display:block;transition:transform .35s ease}
.gallery li{overflow:hidden;border-radius:var(--radius)}
.gallery li:hover img{transform:scale(1.04)}
/* ---------------- scroll reveal (gated by motion level) ---------------- */
@media (prefers-reduced-motion:no-preference){
body.motion-full [data-reveal],body.motion-subtle [data-reveal]{opacity:0;transform:translateY(22px);transition:opacity .6s ease,transform .6s ease;transition-delay:var(--rv-delay,0s)}
body.motion-full [data-reveal].in,body.motion-subtle [data-reveal].in{opacity:1;transform:none}
}
@media (max-width:640px){.cards{grid-template-columns:1fr}.steps{grid-template-columns:1fr}.hero .brand{font-size:2.2rem}.hero .hero-inner{padding:76px 20px 68px}.band{padding:36px 22px}.stats{flex-direction:column}.stats div+div{border-left:0;border-top:1px solid var(--hairline)}}
@media (min-width:900px){.sticky{display:none}}
</style>
{{if .DesignCSS}}<style>{{.DesignCSS}}</style>{{end}}
</head>
<body class="design-{{.Design}} hero-{{.HeroVariant}} motion-{{.MotionLevel}}">
{{if .Announcement}}<div class="announce">{{.Announcement}}</div>{{end}}
<nav class="nav">
<a class="brand" href="{{.HomeURL}}">{{.TenantName}}</a>
<div class="links">
{{if and .Services (.Show "services")}}<a href="#services">{{.D.Services}}</a>{{end}}
{{if and .Areas (.Show "areas")}}<a href="#areas">{{.D.WhereWeOperate}}</a>{{end}}
{{if and .Reviews (.Show "reviews")}}<a href="#reviews">{{.D.ReviewsHeading}}</a>{{end}}
<a href="{{.PartnersURL}}">{{.D.OurPartners}}</a>
</div>
<a class="cta" href="{{.CTA}}">{{.D.BookNow}}</a>
</nav>
<header class="hero">
{{if eq .HeroVariant "video"}}{{if .HeroVideoURL}}<video class="hero-bg" autoplay muted loop playsinline{{if .HeroImageURL}} poster="{{.HeroImageURL}}"{{end}}><source src="{{.HeroVideoURL}}"></video>{{else if .HeroImageURL}}<img class="hero-bg" src="{{.HeroImageURL}}"{{if .HeroSrcset}} srcset="{{.HeroSrcset}}" sizes="100vw"{{end}} alt="" fetchpriority="high">{{end}}
{{else if eq .HeroVariant "split"}}
{{else if and .HeroImageURL (ne .HeroVariant "typographic")}}<img class="hero-bg" src="{{.HeroImageURL}}"{{if .HeroSrcset}} srcset="{{.HeroSrcset}}" sizes="100vw"{{end}} alt="" fetchpriority="high">{{end}}
<div class="hero-inner">
{{if .Eyebrow}}<p class="eyebrow">{{.Eyebrow}}</p>{{end}}
<h1 class="brand">{{.Heading}}</h1>
<p class="tag">{{.HeroTag}}</p>
{{if .ReviewCount}}<span class="rating">★ {{.ReviewAvg}} · {{.ReviewCount}} {{.D.ClientReviews}}</span>{{end}}
<div class="cta-row">
<a class="btn btn-primary" href="{{.CTA}}">{{.CTALabel}}</a>
{{if .WhatsApp}}<a class="btn btn-ghost" href="{{.WhatsApp}}">{{.D.ChatWhatsApp}}</a>{{end}}
</div>
</div>
{{if eq .HeroVariant "split"}}{{if .HeroImageURL}}<div class="hero-media"><img src="{{.HeroImageURL}}"{{if .HeroSrcset}} srcset="{{.HeroSrcset}}" sizes="(max-width:860px) 100vw, 50vw"{{end}} alt="" fetchpriority="high"></div>{{end}}{{end}}
</header>
{{if eq .HeroVariant "typographic"}}<div class="rule"></div>{{end}}
<main>
{{if .Show "trust"}}<div class="trust">
{{if .TrustedPayment}}<span>✓ {{.D.SecurePayment}}</span>{{end}}
{{if .WhatsApp}}<span>✓ {{.D.WhatsAppConfirm}}</span>{{end}}
{{if .ReviewCount}}<span>★ {{.ReviewAvg}} ({{.ReviewCount}})</span>{{end}}
</div>{{end}}
{{if and .Stats (.Show "stats")}}<div class="stats" data-reveal>{{range .Stats}}<div><div class="v">{{.Value}}</div><div class="l">{{.Label}}</div></div>{{end}}</div>{{end}}
{{range .Sections}}<p class="guide" data-reveal>{{.}}</p>{{end}}
{{if and .StoryTitle (.Show "story")}}<section class="story" data-reveal>
<div class="story-copy"><p class="eyebrow">{{.D.StoryEyebrow}}</p><p class="st-t">{{.StoryTitle}}</p><p class="st-b">{{.StoryBody}}</p></div>
{{if .StoryImageURL}}<div class="story-img"><img src="{{.StoryImageURL}}" alt="" loading="lazy"></div>{{end}}
</section>{{end}}
{{if and .Services (.Show "services")}}<h2 id="services">{{.D.Services}}</h2><ul class="cards">{{range .Services}}
<li data-reveal style="--rv-delay:{{.Delay}}"><div class="card-top">{{if .ImageURL}}<img src="{{.ImageURL}}" alt="{{.Name}}" loading="lazy">{{else}}{{.Initial}}{{end}}</div><div class="card-body"><p class="nm">{{.Name}}</p>{{if .Desc}}<p class="ds">{{.Desc}}</p>{{end}}
<div class="card-foot">{{if .PriceLabel}}<span class="pr">{{$.D.FromPrefix}} {{.PriceLabel}}</span>{{else}}<span></span>{{end}}<a href="{{.URL}}">{{$.D.BookNow}} →</a></div></div></li>
{{end}}</ul>{{end}}
{{if and .Fleet (.Show "fleet")}}<h2>{{.D.FleetHeading}}</h2><ul class="fleet">{{range .Fleet}}
<li data-reveal style="--rv-delay:{{.Delay}}"><div class="fl-img">{{if .ImageURL}}<img src="{{.ImageURL}}"{{if .Srcset}} srcset="{{.Srcset}}" sizes="(max-width:640px) 100vw, 33vw"{{end}} alt="{{.Name}}" loading="lazy">{{end}}</div><div class="fl-body">{{if .Class}}<p class="fl-class">{{.Class}}</p>{{end}}<p class="fl-name">{{.Name}}</p>{{if .Blurb}}<p class="fl-blurb">{{.Blurb}}</p>{{end}}</div></li>
{{end}}</ul>{{end}}
{{if and .Gallery (.Show "gallery")}}<ul class="gallery">{{range .Gallery}}<li><img src="{{.}}" alt="" loading="lazy"></li>{{end}}</ul>{{end}}
{{if .Show "steps"}}<h2>{{.D.HowItWorks}}</h2>
<ul class="steps">
<li data-reveal><span class="n">1</span><p class="st">{{.D.Step1Title}}</p><p class="sb">{{.D.Step1Body}}</p></li>
<li data-reveal style="--rv-delay:.08s"><span class="n">2</span><p class="st">{{.D.Step2Title}}</p><p class="sb">{{.D.Step2Body}}</p></li>
<li data-reveal style="--rv-delay:.16s"><span class="n">3</span><p class="st">{{.D.Step3Title}}</p><p class="sb">{{.D.Step3Body}}</p></li>
</ul>{{end}}
{{if and .TrustedBy (.Show "trustedby")}}<div class="marquee" aria-label="{{.D.TrustedByLabel}}"><div class="marquee-inner">{{range .TrustedBy}}<span>{{.}}</span>{{end}}{{range .TrustedBy}}<span aria-hidden="true">{{.}}</span>{{end}}</div></div>{{end}}
</main>
{{if .Show "platform"}}<div class="band-wrap">
<div class="band" data-reveal>
<h2>{{.D.PlatformBand}}</h2>
<div class="feats">{{range .Features}}
<div class="feat"><span class="ic">{{.Icon}}</span><p class="ft">{{.Title}}</p><p class="fb">{{.Body}}</p></div>
{{end}}</div>
{{if .EmbedURL}}<p class="widget-cap">{{.D.WidgetTitle}}</p>
<div class="widget"><iframe src="{{.EmbedURL}}" style="width:100%;border:0;height:400px;display:block" title="{{.D.WidgetTitle}}" loading="lazy"></iframe></div>{{end}}
</div>
</div>{{end}}
<main>
{{if and .Reviews (.Show "reviews")}}<h2 id="reviews">{{.D.ReviewsHeading}}</h2><ul class="reviews">{{range .Reviews}}
<li><div class="stars">{{.Stars}}</div><p class="rt">“{{.Text}}”</p><span class="ra">— {{$.D.VerifiedClient}}</span></li>
{{end}}</ul>{{end}}
{{if and .Areas (.Show "areas")}}<h2 id="areas">{{.D.WhereWeOperate}}</h2><ul class="areas">{{range .Areas}}
<li><a href="{{.URL}}">{{.Name}}</a></li>
{{end}}</ul>{{end}}
{{if .Partners}}<h2>{{.D.OurPartners}}</h2><ul class="plist">{{range .Partners}}
<li>{{.Name}}{{if .Verticals}} <span style="color:var(--ink-muted)">— {{.Verticals}}</span>{{end}}</li>
{{end}}</ul>{{end}}
{{if and .FAQs (.Show "faq")}}<section class="faq"><h2>{{.D.CommonQuestions}}</h2><dl>{{range .FAQs}}
<dt>{{.Q}}</dt><dd>{{.A}}</dd>
{{end}}</dl></section>{{end}}
</main>
{{if .Show "cta"}}<div class="cta-band">
<p class="t">{{.D.CTABandTitle}}</p>
<p class="b">{{.D.CTABandBody}}</p>
<a class="btn" href="{{.CTA}}">{{.CTALabel}}</a>
</div>{{end}}
<div class="sticky">
<a class="btn btn-primary" href="{{.CTA}}">{{.CTALabel}}</a>
{{if .WhatsApp}}<a class="btn btn-ghost" href="{{.WhatsApp}}">{{.D.ChatWhatsApp}}</a>{{end}}
</div>
<footer>
{{.TenantName}} — {{.D.FooterTagline}}<br>
<a href="{{.HomeURL}}">{{.TenantName}}</a> · <a href="{{.PartnersURL}}">{{.D.OurPartners}}</a> · <a href="{{.LinksURL}}">{{.D.BookNow}}</a> · <a href="{{.PrivacyURL}}">Privacy</a> · <a href="{{.ContactURL}}">Contact</a>
</footer>
{{if ne .MotionLevel "none"}}<script>` + siteMotionJS + `</script>{{end}}
</body>
</html>`))

// editorialCSS (Phase 32): the "editorial" layout family — a CSS re-flow of
// the classic DOM, so one semantic structure serves two genuinely distinct
// designs with zero template drift. Oversized serif display, left-aligned
// hero with a masked side image, hairline rules, alternating service rows,
// baseline stats strip. Light-surface design: hero text renders in --ink
// on --bg (the image carries the visual weight, not a dark overlay).
const editorialCSS = template.CSS(`
body.design-editorial{--radius:2px}
body.design-editorial .nav{position:static;background:transparent;color:var(--ink);backdrop-filter:none;-webkit-backdrop-filter:none;border-bottom:1px solid var(--hairline)}
body.design-editorial .nav .brand{color:var(--ink)}
body.design-editorial .nav .links a{color:var(--ink-muted)}
body.design-editorial .nav .links a:hover{color:var(--ink)}
body.design-editorial .hero{text-align:left;background:var(--surface);color:var(--ink)}
body.design-editorial .hero::after{display:none}
body.design-editorial .hero .hero-bg{left:52%;right:0;width:auto;opacity:1;-webkit-mask-image:linear-gradient(90deg,transparent,#000 24%);mask-image:linear-gradient(90deg,transparent,#000 24%)}
body.design-editorial .hero .hero-inner{max-width:1160px;padding:96px 24px 88px}
body.design-editorial .hero .brand{font-size:clamp(2.6rem,6vw,4.8rem);letter-spacing:-.02em;line-height:1.04;max-width:9em}
body.design-editorial .hero .tag{margin:18px 0 0;max-width:480px;color:var(--ink-muted)}
body.design-editorial .hero .rating{color:var(--ink);background:transparent}
body.design-editorial .cta-row{justify-content:flex-start}
body.design-editorial .btn-ghost{border-color:var(--ink);color:var(--ink)}
body.design-editorial .btn-ghost:hover{background:var(--ink);color:#fff}
body.design-editorial main,body.design-editorial .band-wrap{max-width:1160px}
body.design-editorial h2{font-size:.95rem}
body.design-editorial .trust{justify-content:flex-start;margin-top:0}
body.design-editorial .trust span{border:0;border-bottom:1px solid var(--hairline);border-radius:0;box-shadow:none;background:transparent;padding:9px 4px}
body.design-editorial .stats{border:0;border-top:1px solid var(--hairline);border-bottom:1px solid var(--hairline);border-radius:0;background:transparent}
body.design-editorial .stats div{padding:26px 12px;text-align:left}
body.design-editorial .stats .v{font-size:2.2rem;font-weight:400}
body.design-editorial .cards{grid-template-columns:1fr;gap:0}
body.design-editorial .cards li{display:flex;background:transparent;border:0;border-top:1px solid var(--hairline);border-radius:0}
body.design-editorial .cards li:hover{transform:none;box-shadow:none;background:var(--surface-raised)}
body.design-editorial .cards .card-top{flex:0 0 38%;aspect-ratio:auto;font-size:1.4rem}
body.design-editorial .cards li:nth-child(even){flex-direction:row-reverse}
body.design-editorial .cards .card-body{flex:1;padding:28px 26px;align-self:center}
body.design-editorial .cards .card-body .nm{font-size:1.5rem}
body.design-editorial .cards .card-body .ds{-webkit-line-clamp:3;font-size:.95rem}
body.design-editorial .steps li{background:transparent;border:0;border-top:2px solid var(--ink);border-radius:0;padding:20px 4px}
body.design-editorial .band{border-radius:0;padding:64px 48px}
body.design-editorial .reviews li{background:transparent;border:0;border-top:1px solid var(--hairline);border-radius:0}
body.design-editorial .gallery{grid-template-columns:repeat(4,1fr)}
body.design-editorial .gallery img{border-radius:0}
body.design-editorial .areas li a{border-radius:0}
body.design-editorial .cta-band{text-align:left;padding:72px 48px}
@media (max-width:760px){body.design-editorial .hero .hero-bg{left:0;width:100%;opacity:.16;-webkit-mask-image:none;mask-image:none}body.design-editorial .cards li{flex-direction:column}body.design-editorial .cards li:nth-child(even){flex-direction:column}body.design-editorial .gallery{grid-template-columns:1fr 1fr}body.design-editorial .cta-band{padding:56px 24px}}
`)

// siteMotionJS is the site's scroll-reveal script. It lives in one constant
// so the CSP can allow exactly this inline script by its hash (see
// siteMotionCSPHash); without that the browser blocks it and every
// [data-reveal] section stays invisible.
const siteMotionJS = `
(function(){if(window.matchMedia("(prefers-reduced-motion: reduce)").matches){document.querySelectorAll("[data-reveal]").forEach(function(el){el.classList.add("in")});return}
var io=new IntersectionObserver(function(es){es.forEach(function(e){if(e.isIntersecting){e.target.classList.add("in");io.unobserve(e.target)}})},{threshold:.12});
document.querySelectorAll("[data-reveal]").forEach(function(el){io.observe(el)});
var bg=document.querySelector(".hero .hero-bg");
if(bg&&document.body.classList.contains("motion-full")){var ticking=false;window.addEventListener("scroll",function(){if(!ticking){window.requestAnimationFrame(function(){var y=window.scrollY;if(y<window.innerHeight){bg.style.transform="translate3d(0,"+(y*0.18)+"px,0)"}ticking=false});ticking=true}},{passive:true})}})();
`
