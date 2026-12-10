package server

import (
	"strings"
	"testing"
)

func TestDescribe(t *testing.T) {
	for agent, want := range map[string]device{
		"InabaYoke/1.4.0 (iPhone17,1; iOS 18.2)":                                                                                {name: "iPhone 16 Pro", os: "iOS 18.2", appVersion: "1.4.0", model: "iPhone17,1"},
		"InabaYoke/1.4.0 (iPad16,5; iPadOS 18.2)":                                                                               {name: "iPad Pro 13-inch (M4)", os: "iPadOS 18.2", appVersion: "1.4.0", model: "iPad16,5"},
		"InabaYoke/1.4.0 (Mac16,10; macOS 15.2)":                                                                                {name: "Mac mini (2024)", os: "macOS 15.2", appVersion: "1.4.0", model: "Mac16,10"},
		"InabaYoke/2.0 (iPhone99,9; iOS 30.0)":                                                                                  {name: "iPhone99,9", os: "iOS 30.0", appVersion: "2.0", model: "iPhone99,9"},
		"InabaYoke/0.0.1-alpha.37 (google; Pixel 9; Android 15; API 35)":                                                        {name: "Google Pixel 9", os: "Android 15 (API 35)", appVersion: "0.0.1-alpha.37", model: "Pixel 9"},
		"InabaYoke/1.0 (samsung; SM-S921B; Android 14; API 34)":                                                                 {name: "Samsung SM-S921B", os: "Android 14 (API 34)", appVersion: "1.0", model: "SM-S921B"},
		"InabaYoke/1.0 (OnePlus; OnePlus CPH2581; Android 14; API 34)":                                                          {name: "OnePlus CPH2581", os: "Android 14 (API 34)", appVersion: "1.0", model: "OnePlus CPH2581"},
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36": {name: "Chrome · macOS", os: "macOS"},
		"Mozilla/5.0 (iPhone; CPU iPhone OS 18_1 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.1 Mobile/15E148 Safari/604.1": {name: "Safari · iOS · iPhone", os: "iOS 18.1"},
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:133.0) Gecko/20100101 Firefox/133.0":                                                        {name: "Firefox · Windows", os: "Windows"},
		"Mozilla/5.0 (Linux; Android 10; K) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36":                         {name: "Chrome · Android · Phone", os: "Android"},
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36":                                   {name: "Chrome · Linux", os: "Linux"},
		"Mozilla/5.0 (Android 15; Mobile; rv:133.0) Gecko/133.0 Firefox/133.0":                                                                    {name: "Firefox · Android · Phone", os: "Android 15"},
		"": {},
	} {
		if got := describe(agent); got != want {
			t.Errorf("%q: %+v, want %+v", agent, got, want)
		}
	}
}

func TestCutAgent(t *testing.T) {
	if got := cutAgent("InabaYoke/1 (Fo\xe9; X; Android 15; API 35)"); got != "InabaYoke/1 (Fo; X; Android 15; API 35)" {
		t.Errorf("invalid byte: %q", got)
	}
	long := strings.Repeat("a", maxAgent-1) + "é"
	if got := cutAgent(long); got != strings.Repeat("a", maxAgent-1) {
		t.Errorf("cut inside a rune: %q", got[maxAgent-2:])
	}
}
