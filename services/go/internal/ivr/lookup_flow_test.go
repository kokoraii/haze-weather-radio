package ivr

import (
	"context"
	"reflect"
	"testing"
	"time"
)

// fakeLookupPort scripts a caller: each Prompt returns the next input, and
// keys typed after the first come from digits.
type fakeLookupPort struct {
	inputs  []lookupInput
	digits  chan string
	answers []string
	heard   []string // every prompt line played, with its region value
}

func (p *fakeLookupPort) Prompt(_ context.Context, _ string, lineKey string, values map[string]string, _ <-chan time.Time) lookupInput {
	p.heard = append(p.heard, lineKey+":"+values["region"])
	if len(p.inputs) == 0 {
		return lookupInput{}
	}
	input := p.inputs[0]
	p.inputs = p.inputs[1:]
	return input
}

func (p *fakeLookupPort) Say(_ context.Context, _ string, lineKey string, _ map[string]string) {
	p.heard = append(p.heard, lineKey)
}

func (p *fakeLookupPort) Ask(context.Context, string, string, time.Duration) (string, bool) {
	if len(p.answers) == 0 {
		return "", false
	}
	answer := p.answers[0]
	p.answers = p.answers[1:]
	return answer, true
}

func (p *fakeLookupPort) Digits() <-chan string       { return p.digits }
func (p *fakeLookupPort) StartVoice() <-chan pcmFrame { return nil }
func (p *fakeLookupPort) StopVoice()                  {}

func newFakeLookupPort(first []string, rest ...string) *fakeLookupPort {
	port := &fakeLookupPort{digits: make(chan string, len(rest)+1)}
	for _, digit := range first {
		port.inputs = append(port.inputs, lookupInput{digit: digit})
	}
	for _, digit := range rest {
		port.digits <- digit
	}
	return port
}

func testLookupService(t *testing.T, records ...locationRecord) *Service {
	t.Helper()
	enabled, disabled := true, false
	prompts := defaultPromptConfig()
	menu := prompts.Menus[lookupMenu]
	menu.Timeout = 50 * time.Millisecond
	prompts.Menus[lookupMenu] = menu
	cfg := loadedConfig{
		IVR: Config{DefaultLanguage: "en-CA", Search: searchConfig{
			Enabled: &enabled, VoiceEnabled: &disabled,
			MultitapWindow: 700 * time.Millisecond, IdleSubmit: 3 * time.Second,
		}},
		Feeds:   []feedXML{testFeedWithLanguages("sk-0001", "en-CA")},
		Prompts: prompts,
	}
	return &Service{cfg: cfg, resolver: resolverWithHelloWeather(cfg, records...), searchIndex: testLocationSearchIndex(t)}
}

var saskatoonHelloWeather = locationRecord{Code: "06040", Source: "hello_weather", Name: "Saskatoon", Province: "SK"}

func TestRunLocationLookupProvinceDigitThenNumber(t *testing.T) {
	service := testLookupService(t, saskatoonHelloWeather)
	port := newFakeLookupPort([]string{"6", "4"}, "#", "0", "#")
	location, outcome := service.runLocationLookup(context.Background(), port, lookupRequest{Language: "en-CA"})
	if outcome != lookupFound || location.Code != "06040" {
		t.Fatalf("outcome %d location %#v, want Saskatoon", outcome, location)
	}
	want := []string{"main_keypad:", "main_region_keypad:Saskatchewan"}
	if !reflect.DeepEqual(port.heard, want) {
		t.Fatalf("prompts = %q, want %q", port.heard, want)
	}
}

func TestRunLocationLookupOutcomes(t *testing.T) {
	tests := []struct {
		name  string
		port  *fakeLookupPort
		want  lookupOutcome
		heard []string
	}{
		{name: "zero asks for the geophysical alert", port: newFakeLookupPort([]string{"0"}, "#"), want: lookupGeophysical, heard: []string{"main_keypad:"}},
		{name: "silence", port: newFakeLookupPort(nil), want: lookupNoInput, heard: []string{"main_keypad:"}},
		{
			name: "no match on every attempt",
			port: newFakeLookupPort([]string{"9", "9", "9"}, "9", "#", "9", "#", "9", "#"),
			want: lookupExhausted,
			heard: []string{
				"main_keypad:", "no_match", "main_keypad:", "no_match", "main_keypad:", "no_match",
			},
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			service := testLookupService(t, saskatoonHelloWeather)
			_, outcome := service.runLocationLookup(context.Background(), test.port, lookupRequest{Language: "en-CA"})
			if outcome != test.want {
				t.Fatalf("outcome = %d, want %d", outcome, test.want)
			}
			if !reflect.DeepEqual(test.port.heard, test.heard) {
				t.Fatalf("prompts = %q, want %q", test.port.heard, test.heard)
			}
		})
	}
}

func TestCollectLookupKeysAutoSubmitsValidCode(t *testing.T) {
	service := testLookupService(t, saskatoonHelloWeather)
	digits := make(chan string, 8)
	for _, digit := range []string{"6", "0", "4", "0"} {
		digits <- digit
	}
	startedAt := time.Now()
	keys := service.collectLookupKeys(context.Background(), digits, "0", nationwideScope())
	elapsed := time.Since(startedAt)
	if got := lookupDigits(keys); got != "06040" {
		t.Fatalf("keys = %q", got)
	}
	if elapsed < 900*time.Millisecond || elapsed > 1500*time.Millisecond {
		t.Fatalf("auto-submit delay = %s, want about one second", elapsed)
	}
}

func TestCollectLookupKeysAutoSubmitsNumberInsideRegion(t *testing.T) {
	service := testLookupService(t, saskatoonHelloWeather)
	digits := make(chan string, 1)
	digits <- "0"
	startedAt := time.Now()
	keys := service.collectLookupKeys(context.Background(), digits, "4", newLookupScope("en-CA", "SK", "", false))
	if got := lookupDigits(keys); got != "40" {
		t.Fatalf("keys = %q", got)
	}
	if elapsed := time.Since(startedAt); elapsed > 2500*time.Millisecond {
		t.Fatalf("regional number waited %s for the idle timeout instead of auto-submitting", elapsed)
	}
}

func TestCollectLookupKeysWaitsForLongerHelloWeatherShortCode(t *testing.T) {
	service := testLookupService(t,
		locationRecord{Code: "03013", Source: "hello_weather", Name: "Saint-Jérôme", Province: "QC", Forecast: "qc-13"},
		locationRecord{Code: "03133", Source: "hello_weather", Name: "Quebec", Province: "QC", Forecast: "qc-133"},
	)
	digits := make(chan string, 4)
	digits <- "1"
	digits <- "3"
	go func() {
		time.Sleep(750 * time.Millisecond)
		digits <- "3"
	}()
	keys := service.collectLookupKeys(context.Background(), digits, "3", nationwideScope())
	if got := lookupDigits(keys); got != "3133" {
		t.Fatalf("keys = %q, want 3133", got)
	}
}

func TestCollectLookupKeysStarErasesLastKey(t *testing.T) {
	service := testLookupService(t)
	digits := make(chan string, 4)
	for _, digit := range []string{"8", "*", "7", "#"} {
		digits <- digit
	}
	if got := lookupDigits(service.collectLookupKeys(context.Background(), digits, "7", nationwideScope())); got != "77" {
		t.Fatalf("keys = %q, want 77", got)
	}
}

func TestLocationCodeAutoSubmitDelayUsesTwoSecondsForShortCodes(t *testing.T) {
	service := testLookupService(t, saskatoonHelloWeather)
	if delay, ok := service.locationCodeAutoSubmitDelay("640", "640"); !ok || delay != 2*time.Second {
		t.Fatalf("short-code delay=%s ok=%v", delay, ok)
	}
	if delay, ok := service.locationCodeAutoSubmitDelay("06040", "06040"); !ok || delay != time.Second {
		t.Fatalf("full-code delay=%s ok=%v", delay, ok)
	}
}
