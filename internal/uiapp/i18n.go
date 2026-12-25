package uiapp

import (
	_ "embed"
	"encoding/json"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/egoist/mygo"
)

// The app is written in Chinese: every text it shows is said in Chinese in
// the code, through tr, and locales/en.json says it in English, keyed by
// the Chinese. A text without an English one stays Chinese.

//go:embed locales/en.json
var enCatalog []byte

var (
	enOnce  sync.Once
	enTexts map[string]string

	// english is whether the app shows English. Tests and the phone apps
	// stay in Chinese until UseAppLanguage.
	english atomic.Bool
)

// Language tags the app is written in; the first is what readers of any
// other language get.
var appLanguages = []string{"en", "zh-Hans"}

// UseAppLanguage makes the app show the language the user reads, of
// English and Chinese, or the one chosen in settings, and follow its
// changes. Call it once, before the app runs.
func UseAppLanguage() {
	mygo.App.SetLanguages(appLanguages...)
	setShownLanguage(mygo.App.Locale())
	mygo.App.OnLocaleChanged(setShownLanguage)
	mygo.App.WhenReady(func() {
		setShownLanguage(mygo.App.Locale())
		chosen.Store(normalizeChoice(mygo.App.ChosenLocale()))
	})
}

func setShownLanguage(tag string) {
	english.Store(!strings.HasPrefix(strings.ToLower(tag), "zh"))
}

// tr says text in the language the app shows. Texts are written for a Mac: elsewhere 这台 Mac is
// 这台电脑.
func tr(text string) string {
	s := said(text)
	if runtime.GOOS != "darwin" {
		s = notMac.Replace(s)
	}
	return s
}

var notMac = strings.NewReplacer(
	"这台 Mac ", "这台电脑", "这台 Mac", "这台电脑",
	"此 Mac", "这台电脑",
	"this Mac", "this computer", "This Mac", "This computer",
)

func said(text string) string {
	if !english.Load() {
		return text
	}
	enOnce.Do(loadEnglish)
	if s, ok := enTexts[text]; ok && s != "" {
		return s
	}
	return text
}

func loadEnglish() {
	enTexts = map[string]string{}
	_ = json.Unmarshal(enCatalog, &enTexts)
}

// languageChoices are the settings' choices: "" follows the system.
var languageChoices = []string{"", "zh-Hans", "en"}

func languageChoiceLabel(tag string) string {
	switch tag {
	case "zh-Hans":
		return "简体中文"
	case "en":
		return "English"
	}
	return tr("跟随系统")
}

// chosen is the settings' choice, one of languageChoices: read once on the
// main thread, as App.ChosenLocale waits for it.
var chosen atomic.Value

func chosenLanguage() string {
	s, _ := chosen.Load().(string)
	return s
}

// chooseLanguage shows tag, one of languageChoices, from now on.
func chooseLanguage(tag string) {
	chosen.Store(tag)
	mygo.App.SetLocale(tag)
}

func normalizeChoice(tag string) string {
	switch {
	case tag == "":
		return ""
	case strings.HasPrefix(tag, "zh"):
		return "zh-Hans"
	default:
		return "en"
	}
}
