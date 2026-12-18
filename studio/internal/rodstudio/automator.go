package rodstudio

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-rod/rod"
	"github.com/go-rod/rod/lib/launcher"

	"videocreator/studio/internal/config"
	"videocreator/studio/internal/logbus"
	"videocreator/studio/internal/model"
)

// Automator drives YouTube Studio UI via persistent Chrome/Edge with go-rod/rod (no leakless.exe).
type Automator struct {
	cfg *config.Config
	bus *logbus.Bus
}

// NewAutomator creates a go-rod/rod YouTube Studio automator.
func NewAutomator(cfg *config.Config, bus *logbus.Bus) *Automator {
	return &Automator{cfg: cfg, bus: bus}
}

func (a *Automator) profileDir() string {
	return filepath.Join(a.cfg.SecretsDir, "rod_studio_profile")
}

func (a *Automator) launchBrowser() (*rod.Browser, error) {
	prof := a.profileDir()
	if err := os.MkdirAll(prof, 0o755); err != nil {
		return nil, err
	}

	// CRITICAL Windows Defender & Google login safeguards:
	// - Leakless(false) avoids Windows Defender false-positive quarantine of leakless.exe.
	// - Delete("enable-automation") + disable-blink-features=AutomationControlled prevents Google login blocks.
	l := launcher.New().
		Leakless(false).
		UserDataDir(prof).
		Delete("enable-automation").
		Set("disable-blink-features", "AutomationControlled").
		Headless(false)

	bin := a.cfg.ChromeBin
	if bin == "" {
		if path, found := launcher.LookPath(); found {
			bin = path
		}
	}
	if bin == "" {
		return nil, fmt.Errorf("Chrome or Edge executable not found on this machine")
	}
	l = l.Bin(bin)

	controlURL, err := l.Launch()
	if err != nil {
		return nil, fmt.Errorf("launch browser (%s): %w", bin, err)
	}
	browser := rod.New().ControlURL(controlURL)
	if err := browser.Connect(); err != nil {
		return nil, fmt.Errorf("connect rod browser: %w", err)
	}
	return browser, nil
}

// ConnectStudio opens YouTube Studio in the persistent Chrome profile so the user can sign in once.
func (a *Automator) ConnectStudio(ctx context.Context) error {
	a.bus.Infof("rodstudio", "Opening YouTube Studio in persistent Chrome profile (%s)...", a.profileDir())
	browser, err := a.launchBrowser()
	if err != nil {
		return err
	}
	defer func() { _ = browser.Close() }()
	return a.openAndWaitLogin(ctx, browser)
}

func (a *Automator) openAndWaitLogin(ctx context.Context, browser *rod.Browser) error {
	page := browser.MustPage("https://studio.youtube.com")
	a.bus.Infof("rodstudio", "Please sign into YouTube Studio in the opened Chrome window (waiting up to 3 minutes)...")

	deadline := time.Now().Add(3 * time.Minute)
	for time.Now().Before(deadline) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
		info, err := page.Info()
		if err != nil {
			// User closed the browser window after signing in.
			a.bus.Infof("rodstudio", "YouTube Studio login window closed; profile saved.")
			return nil
		}
		if strings.HasPrefix(info.URL, "https://studio.youtube.com/channel/") {
			a.bus.Infof("rodstudio", "Verified active YouTube Studio session (%s).", info.URL)
			time.Sleep(2 * time.Second)
			return nil
		}
		time.Sleep(2 * time.Second)
	}
	return fmt.Errorf("timed out waiting for YouTube Studio sign-in")
}

// ApplyStudioEnhancements runs isolated End Screen, Info Cards, Paid Promotion/Language/Moderation/Disclosure/Schedule, and Pin Comment steps.
func (a *Automator) ApplyStudioEnhancements(
	ctx context.Context,
	videoID string,
	seo *model.SeoPackage,
	pub model.PublishConfig,
	masterDurSec float64,
	debugDir string,
) *model.StudioEnhancementReport {
	rep := &model.StudioEnhancementReport{
		EndScreenStatus:         "skipped",
		InfoCardsStatus:         "skipped",
		PinCommentStatus:        "skipped",
		ScheduleStatus:          "skipped",
		DisclosureStatus:        "skipped",
		VideoLanguageStatus:     "skipped",
		PaidPromoStatus:         "skipped",
		CommentModerationStatus: "skipped",
	}
	_ = os.MkdirAll(debugDir, 0o755)

	browser, err := a.launchBrowser()
	if err != nil {
		rep.EndScreenStatus = "error: " + err.Error()
		return rep
	}
	defer func() { _ = browser.Close() }()

	editURL := fmt.Sprintf("https://studio.youtube.com/video/%s/edit", videoID)
	page := browser.MustPage(editURL)
	_ = page.Timeout(30 * time.Second).WaitLoad()

	// Check login state first.
	if info, err := page.Info(); err == nil && strings.Contains(info.URL, "accounts.google.com") {
		shot := a.captureDebug(page, debugDir, "login_required")
		if shot != "" {
			rep.DebugScreenshots = append(rep.DebugScreenshots, shot)
		}
		msg := "needs_login: click 'Connect YouTube Studio (Rod)' first"
		rep.EndScreenStatus = msg
		rep.InfoCardsStatus = msg
		rep.PinCommentStatus = msg
		rep.PaidPromoStatus = msg
		rep.CommentModerationStatus = msg
		if strings.TrimSpace(pub.VideoLanguage) != "none" {
			rep.VideoLanguageStatus = msg
		}
		if pub.AIDisclosure {
			rep.DisclosureStatus = msg
		}
		a.bus.Warnf("rodstudio", "%s", msg)
		return rep
	}

	rep.EndScreenStatus = a.safeStep("end_screen", debugDir, page, func() error {
		return a.applyEndScreen(page, seo)
	}, &rep.DebugScreenshots)

	rep.InfoCardsStatus = a.safeStep("info_cards", debugDir, page, func() error {
		return a.applyInfoCards(page, seo, masterDurSec)
	}, &rep.DebugScreenshots)

	a.applyDetailsAndSchedule(page, pub, debugDir, rep)

	if seo != nil && strings.TrimSpace(seo.PinnedComment) != "" {
		rep.PinCommentStatus = a.safeStep("pin_comment", debugDir, page, func() error {
			return a.applyPinComment(browser, videoID)
		}, &rep.DebugScreenshots)
	}

	return rep
}

func (a *Automator) safeStep(name, debugDir string, page *rod.Page, fn func() error, shots *[]string) (status string) {
	defer func() {
		if r := recover(); r != nil {
			status = fmt.Sprintf("needs_manual: panic %v", r)
			if s := a.captureDebug(page, debugDir, name); s != "" {
				*shots = append(*shots, s)
			}
		}
	}()
	if err := fn(); err != nil {
		a.bus.Warnf("rodstudio", "%s step needs manual check: %v", name, err)
		if s := a.captureDebug(page, debugDir, name); s != "" {
			*shots = append(*shots, s)
		}
		return "needs_manual: " + err.Error()
	}
	a.bus.Infof("rodstudio", "%s step applied.", name)
	return "applied"
}

func (a *Automator) applyEndScreen(page *rod.Page, seo *model.SeoPackage) error {
	btn, err := page.Timeout(10 * time.Second).ElementR("button, ytcp-button", "(?i)(End screen|Layar akhir)")
	if err != nil {
		return fmt.Errorf("End screen button not found")
	}
	if err := btn.Click("left", 1); err != nil {
		return err
	}
	time.Sleep(2 * time.Second)

	// Try importing from a recent video or selecting a template (1 video + 1 subscribe).
	if imp, err := page.Timeout(4 * time.Second).ElementR("button, ytcp-button", "(?i)(Import from video|Impor dari video)"); err == nil {
		_ = imp.Click("left", 1)
		time.Sleep(1500 * time.Millisecond)
		if card, err := page.Timeout(4 * time.Second).Element("ytcp-entity-card"); err == nil {
			_ = card.Click("left", 1)
			time.Sleep(1 * time.Second)
		}
	} else if tpl, err := page.Timeout(4 * time.Second).Element(".template-option, ytg-endscreen-template"); err == nil {
		_ = tpl.Click("left", 1)
		time.Sleep(1 * time.Second)
	} else {
		_ = seo
		return fmt.Errorf("no end screen template/import selector matched")
	}

	if save, err := page.Timeout(5 * time.Second).ElementR("button, ytcp-button", "^(?i)(Save|Simpan)$"); err == nil {
		if err := save.Click("left", 1); err != nil {
			return err
		}
		time.Sleep(1500 * time.Millisecond)
	}
	return nil
}

func (a *Automator) applyInfoCards(page *rod.Page, seo *model.SeoPackage, masterDurSec float64) error {
	if seo == nil || len(seo.RelatedVideos) == 0 {
		return fmt.Errorf("no related channel videos available for cards")
	}
	btn, err := page.Timeout(10 * time.Second).ElementR("button, ytcp-button", "(?i)^(Cards|Kartu)$")
	if err != nil {
		return fmt.Errorf("Cards button not found")
	}
	if err := btn.Click("left", 1); err != nil {
		return err
	}
	time.Sleep(2 * time.Second)

	// Click "+ Card" -> "Video" for the top mood-matched channel video.
	addBtn, err := page.Timeout(5 * time.Second).ElementR("button, ytcp-button", "(?i)(Card|Kartu|Video)")
	if err != nil {
		return fmt.Errorf("add card selector not found")
	}
	_ = addBtn.Click("left", 1)
	time.Sleep(1 * time.Second)

	if vidOpt, err := page.Timeout(4 * time.Second).ElementR("tp-yt-paper-item, ytcp-ve", "(?i)Video"); err == nil {
		_ = vidOpt.Click("left", 1)
		time.Sleep(1500 * time.Millisecond)
	}

	if searchBox, err := page.Timeout(4 * time.Second).Element("input#search-input, input[placeholder*='Search'], input[placeholder*='Cari']"); err == nil {
		_ = searchBox.Input(seo.RelatedVideos[0].Title)
		time.Sleep(1500 * time.Millisecond)
		if first, err := page.Timeout(4 * time.Second).Element("ytcp-entity-card"); err == nil {
			_ = first.Click("left", 1)
			time.Sleep(1 * time.Second)
		}
	}
	_ = masterDurSec

	if save, err := page.Timeout(5 * time.Second).ElementR("button, ytcp-button", "^(?i)(Save|Simpan)$"); err == nil {
		_ = save.Click("left", 1)
		time.Sleep(1500 * time.Millisecond)
	}
	return nil
}

func clickShowMoreIfPresent(page *rod.Page) {
	if more, err := page.Timeout(5 * time.Second).ElementR("button, ytcp-button", "(?i)(Show more|Tampilkan lebih banyak|Tampilkan lainnya)"); err == nil {
		_ = more.Click("left", 1)
		time.Sleep(1200 * time.Millisecond)
	}
}

func clickSaveIfChanged(page *rod.Page) {
	time.Sleep(600 * time.Millisecond)
	if save, err := page.Timeout(5 * time.Second).ElementR("button#save, ytcp-button#save, button, ytcp-button", "^(?i)(Save|Simpan)$"); err == nil {
		_ = save.Click("left", 1)
		time.Sleep(1500 * time.Millisecond)
	}
}

func (a *Automator) applyDetailsAndSchedule(page *rod.Page, pub model.PublishConfig, debugDir string, rep *model.StudioEnhancementReport) {
	clickShowMoreIfPresent(page)
	needsSave := false

	if pub.AIDisclosure {
		rep.DisclosureStatus = a.safeStep("ai_disclosure", debugDir, page, func() error {
			res, err := page.Timeout(8 * time.Second).Eval(`() => {
				const findContainer = () => {
					const direct = document.querySelector('ytcp-video-metadata-altered-content, #altered-content');
					if (direct) return direct;
					const candidates = document.querySelectorAll('ytcp-form-section, section, div');
					for (const el of candidates) {
						const txt = (el.innerText || '').trim();
						if (!txt) continue;
						const lower = txt.toLowerCase();
						if ((lower.includes('altered content') || lower.includes('altered or synthetic') || lower.includes('konten yang diubah') || lower.includes('konten sintetis')) &&
							!lower.includes('made for kids') &&
							!lower.includes('dibuat untuk anak') &&
							el.querySelector('tp-yt-paper-radio-button')) {
							return el;
						}
					}
					return null;
				};
				const container = findContainer();
				if (!container) return 'not_found';
				container.scrollIntoView({ block: 'center' });
				const radios = container.querySelectorAll('tp-yt-paper-radio-button');
				for (const r of radios) {
					const label = (r.innerText || r.getAttribute('aria-label') || '').trim().toLowerCase();
					if (label === 'yes' || label.startsWith('yes') || label === 'ya' || label.startsWith('ya')) {
						if (r.getAttribute('aria-checked') === 'true' || r.hasAttribute('checked')) {
							return 'already_set';
						}
						r.click();
						return 'clicked';
					}
				}
				return 'not_found';
			}`)
			if err != nil {
				return err
			}
			state := res.Value.Str()
			if state == "not_found" {
				return fmt.Errorf("altered content Yes/Ya radio not found")
			}
			if state == "clicked" {
				needsSave = true
			}
			return nil
		}, &rep.DebugScreenshots)
	}

	hasPaid := pub.PaidPromotion != nil && *pub.PaidPromotion
	rep.PaidPromoStatus = a.safeStep("paid_promotion", debugDir, page, func() error {
		res, err := page.Timeout(8 * time.Second).Eval(`(wantPaid) => {
			const findContainer = () => {
				const direct = document.querySelector('ytcp-video-metadata-paid-product-placement, #paid-product-placement');
				if (direct) return direct;
				const candidates = document.querySelectorAll('ytcp-form-section, section, div');
				for (const el of candidates) {
					const txt = (el.innerText || '').trim();
					if (!txt) continue;
					const lower = txt.toLowerCase();
					if ((lower.includes('promosi berbayar') || lower.includes('paid promotion')) &&
						(el.querySelector('tp-yt-paper-radio-button') || el.querySelector('ytcp-checkbox-lit, tp-yt-paper-checkbox'))) {
						return el;
					}
				}
				return null;
			};
			const container = findContainer();
			if (!container) return 'not_found';
			container.scrollIntoView({ block: 'center' });

			const radios = container.querySelectorAll('tp-yt-paper-radio-button');
			if (radios.length > 0) {
				for (const r of radios) {
					const label = (r.innerText || r.getAttribute('aria-label') || '').trim().toLowerCase();
					const matchesTarget = wantPaid
						? (label === 'ya' || label === 'yes' || label.startsWith('ya,') || label.startsWith('yes,') || label.includes('menyertakan promosi') || label.includes('includes paid promotion') || label.includes('contains paid promotion'))
						: (label.includes('tidak, video saya tidak menyertakan promosi berbayar') || label.includes('tidak menyertakan') || label.includes('no, my video does not include paid promotion') || label.includes('does not include paid promotion') || label === 'tidak' || label === 'no' || label.startsWith('tidak,') || label.startsWith('no,'));
					if (matchesTarget) {
						const checked = r.getAttribute('aria-checked') === 'true' || r.hasAttribute('checked');
						if (checked) return 'already_set';
						r.click();
						return 'clicked';
					}
				}
				return 'not_found';
			}

			const cb = container.querySelector('ytcp-checkbox-lit, tp-yt-paper-checkbox');
			if (!cb) return 'not_found';
			const checked = cb.getAttribute('aria-checked') === 'true' || cb.hasAttribute('checked');
			if (checked === Boolean(wantPaid)) return 'already_set';
			cb.click();
			return 'clicked';
		}`, hasPaid)
		if err != nil {
			return err
		}
		state := res.Value.Str()
		if state == "not_found" {
			return fmt.Errorf("paid promotion control not found")
		}
		if state == "clicked" {
			needsSave = true
		}
		return nil
	}, &rep.DebugScreenshots)

	langCode := strings.ToLower(strings.TrimSpace(pub.VideoLanguage))
	if langCode == "" {
		langCode = "en"
	}
	if langCode != "none" {
		rep.VideoLanguageStatus = a.safeStep("video_language", debugDir, page, func() error {
			res, err := page.Timeout(8 * time.Second).Eval(`(langCode) => {
				const wantTokens = langCode === 'id' ? ['indonesia', 'indonesian'] : ['inggris', 'english'];
				const sec = (() => {
					const direct = document.querySelector('ytcp-video-metadata-language, #language-input');
					if (direct) return direct;
					const candidates = document.querySelectorAll('ytcp-form-section, section, div');
					for (const el of candidates) {
						const lower = (el.innerText || '').toLowerCase();
						if ((lower.includes('bahasa video') || lower.includes('video language')) &&
							el.querySelector('ytcp-text-dropdown-trigger, ytcp-dropdown-trigger, [role="button"]')) {
							return el;
						}
					}
					return null;
				})();
				if (!sec) return 'not_found';
				sec.scrollIntoView({ block: 'center' });
				const trigger = sec.querySelector('ytcp-text-dropdown-trigger, ytcp-dropdown-trigger, [role="button"]') || sec;
				const currentText = (trigger.innerText || trigger.textContent || '').trim().toLowerCase();
				for (const tok of wantTokens) {
					if (currentText.includes(tok)) {
						return 'already_set';
					}
				}
				trigger.click();
				return 'opened';
			}`, langCode)
			if err != nil {
				return err
			}
			state := res.Value.Str()
			if state == "not_found" {
				return fmt.Errorf("video language selector not found")
			}
			if state == "already_set" {
				return nil
			}
			time.Sleep(700 * time.Millisecond)
			pickRes, err := page.Timeout(6 * time.Second).Eval(`(langCode) => {
				const exactTokens = langCode === 'id' ? ['indonesia', 'indonesian', 'bahasa indonesia'] : ['inggris', 'english'];
				const items = document.querySelectorAll('tp-yt-paper-item, ytcp-ve, [role="option"]');
				let fallback = null;
				for (const it of items) {
					const txt = (it.innerText || it.textContent || '').trim().toLowerCase();
					if (!txt) continue;
					for (const tok of exactTokens) {
						if (txt === tok) {
							it.click();
							return 'picked';
						}
						if (!fallback && txt.startsWith(tok)) {
							fallback = it;
						}
					}
				}
				if (fallback) {
					fallback.click();
					return 'picked';
				}
				return 'item_not_found';
			}`, langCode)
			if err != nil {
				return err
			}
			if pickRes.Value.Str() != "picked" {
				return fmt.Errorf("video language option %q not found in dropdown", langCode)
			}
			needsSave = true
			return nil
		}, &rep.DebugScreenshots)
	}

	modMode := strings.ToLower(strings.TrimSpace(pub.CommentModeration))
	if modMode == "" {
		modMode = "standard"
	}
	rep.CommentModerationStatus = a.safeStep("comment_moderation", debugDir, page, func() error {
		res, err := page.Timeout(8 * time.Second).Eval(`(modMode) => {
			const findSection = () => {
				const direct = document.querySelector('ytcp-comment-moderation-settings, ytcp-video-metadata-comments, #comment-moderation');
				if (direct) return direct;
				const candidates = document.querySelectorAll('ytcp-form-section, section, div');
				for (const el of candidates) {
					const lower = (el.innerText || '').toLowerCase();
					if ((lower.includes('komentar dan rating') || lower.includes('comments and ratings') || lower.includes('moderasi') || lower.includes('moderation')) &&
						el.querySelector('tp-yt-paper-radio-button')) {
						return el;
					}
				}
				return null;
			};
			const sec = findSection();
			if (!sec) return 'not_found';
			sec.scrollIntoView({ block: 'center' });

			let changed = false;
			const radios = Array.from(sec.querySelectorAll('tp-yt-paper-radio-button'));

			// Ensure comments are enabled ("Aktif" / "On") if Off is currently checked.
			for (const r of radios) {
				const label = (r.innerText || r.getAttribute('aria-label') || '').trim().toLowerCase();
				if (label === 'aktif' || label === 'on') {
					const checked = r.getAttribute('aria-checked') === 'true' || r.hasAttribute('checked');
					if (!checked) {
						r.click();
						changed = true;
					}
					break;
				}
			}

			const wantList = (() => {
				if (modMode === 'none') return ['tidak ada', 'none'];
				if (modMode === 'strict') return ['ketat', 'strict'];
				if (modMode === 'hold_all') return ['tahan semua', 'hold all'];
				return ['standar', 'standard', 'dasar', 'basic'];
			})();

			let bestMatch = null;
			for (const tok of wantList) {
				for (const r of radios) {
					const label = (r.innerText || r.getAttribute('aria-label') || '').trim().toLowerCase();
					if (label === tok || label.startsWith(tok + '\n') || label.startsWith(tok + ' ')) {
						bestMatch = r;
						break;
					}
				}
				if (bestMatch) break;
			}
			if (!bestMatch) {
				for (const tok of wantList) {
					for (const r of radios) {
						const label = (r.innerText || r.getAttribute('aria-label') || '').trim().toLowerCase();
						if (label.includes(tok)) {
							bestMatch = r;
							break;
						}
					}
					if (bestMatch) break;
				}
			}
			if (!bestMatch) {
				return changed ? 'clicked' : 'not_found';
			}
			const checked = bestMatch.getAttribute('aria-checked') === 'true' || bestMatch.hasAttribute('checked');
			if (!checked) {
				bestMatch.click();
				return 'clicked';
			}
			return changed ? 'clicked' : 'already_set';
		}`, modMode)
		if err != nil {
			return err
		}
		state := res.Value.Str()
		if state == "not_found" {
			return fmt.Errorf("comment moderation %q option not found", modMode)
		}
		if state == "clicked" {
			needsSave = true
		}
		return nil
	}, &rep.DebugScreenshots)

	if needsSave {
		clickSaveIfChanged(page)
	}

	if pub.ScheduleAt != "" {
		rep.ScheduleStatus = a.safeStep("schedule", debugDir, page, func() error {
			visBtn, err := page.Timeout(5 * time.Second).Element("ytcp-video-metadata-visibility")
			if err != nil {
				return fmt.Errorf("visibility selector not found")
			}
			_ = visBtn.Click("left", 1)
			time.Sleep(1 * time.Second)
			return fmt.Errorf("manual confirm recommended for exact date/time %s", pub.ScheduleAt)
		}, &rep.DebugScreenshots)
	}
}

func (a *Automator) applyPinComment(browser *rod.Browser, videoID string) error {
	commentsURL := fmt.Sprintf("https://studio.youtube.com/video/%s/comments", videoID)
	p := browser.MustPage(commentsURL)
	defer func() { _ = p.Close() }()
	_ = p.Timeout(20 * time.Second).WaitLoad()
	time.Sleep(2 * time.Second)

	menuBtn, err := p.Timeout(8 * time.Second).Element("ytcp-comment-thread button[aria-label*='Action'], ytcp-comment-thread button[aria-label*='Tindakan'], ytcp-comment-thread ytcp-icon-button")
	if err != nil {
		return fmt.Errorf("no comment thread found yet (comments may require non-Private visibility)")
	}
	if err := menuBtn.Click("left", 1); err != nil {
		return err
	}
	time.Sleep(800 * time.Millisecond)

	pinItem, err := p.Timeout(5 * time.Second).ElementR("tp-yt-paper-item, ytcp-ve", "(?i)(Pin|Sematkan)")
	if err != nil {
		return fmt.Errorf("Pin menu item not found")
	}
	if err := pinItem.Click("left", 1); err != nil {
		return err
	}
	time.Sleep(800 * time.Millisecond)

	if confirm, err := p.Timeout(4 * time.Second).ElementR("button, ytcp-button", "^(?i)(Pin|Sematkan)$"); err == nil {
		_ = confirm.Click("left", 1)
		time.Sleep(1 * time.Second)
	}
	return nil
}

func (a *Automator) captureDebug(page *rod.Page, debugDir, name string) string {
	b, err := page.Screenshot(false, nil)
	if err != nil {
		return ""
	}
	out := filepath.Join(debugDir, fmt.Sprintf("%s_%d.png", name, time.Now().Unix()))
	if os.WriteFile(out, b, 0o644) == nil {
		return out
	}
	return ""
}
