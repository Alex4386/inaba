package server

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"connectrpc.com/connect/v2"
	"github.com/mileusna/useragent"
)

// maxAgent is how much of a User-Agent is kept.
const maxAgent = 256

// callerAgent is the User-Agent a call came with, cut to maxAgent.
func callerAgent(ctx context.Context) string {
	info, ok := connect.CallInfoForServerContext(ctx)
	if !ok {
		return ""
	}
	return cutAgent(info.RequestHeader().Get("User-Agent"))
}

// cutAgent keeps it valid UTF-8, which the proto strings made from it must be: net/http lets other bytes through.
func cutAgent(agent string) string {
	agent = strings.ToValidUTF8(agent, "")
	if len(agent) <= maxAgent {
		return agent
	}
	n := maxAgent
	for !utf8.RuneStart(agent[n]) {
		n--
	}
	return agent[:n]
}

// device is what a sign-in is on, as LoginSession and SignedInApp say it.
type device struct {
	name, os, appVersion, model string
}

// appAgent is the User-Agent inaba's apps send: "InabaYoke/1.4 (iPhone17,1; iOS 18.2)" from Apple's
// systems (the model identifier, then the system), "InabaYoke/1.4 (Google; Pixel 9; Android 15; API 35)"
// from Android (the manufacturer and model, the system and its API level). A browser's goes on past ")".
var appAgent = regexp.MustCompile(`^[A-Za-z][\w.-]*/(\S+) \(([^()]*)\)$`)

// describe reads a User-Agent: an app's as appAgent has it, any other as a browser's.
func describe(agent string) device {
	if agent == "" {
		return device{}
	}
	if m := appAgent.FindStringSubmatch(agent); m != nil {
		parts := strings.Split(m[2], "; ")
		switch len(parts) {
		case 2:
			name := appleModels[parts[0]]
			if name == "" {
				name = parts[0]
			}
			return device{name: name, os: parts[1], appVersion: m[1], model: parts[0]}
		case 4:
			maker, model := parts[0], parts[1]
			name := model
			// Most makers put their name in front of the model already ("Pixel 9" does not, "SM-S921B" does not, "Redmi Note 13" is Xiaomi's).
			if !strings.HasPrefix(strings.ToLower(model), strings.ToLower(maker)) {
				name = titleCase(maker) + " " + model
			}
			return device{name: name, os: parts[2] + " (" + parts[3] + ")", appVersion: m[1], model: model}
		}
	}
	ua := useragent.Parse(agent)
	kind, version := ua.Device, ua.OSVersion
	// Browsers freeze what they say of the system: Chrome on Android "Android 10; K" whatever the phone,
	// every Mac browser macOS 10.15, Windows 11 as 10's "NT 10.0"; Linux's "version" is the architecture.
	if kind == "K" || ua.OS == "macOS" && strings.HasPrefix(version, "10.15") || ua.OS == "Windows" && version == "10.0" || ua.OS == "Linux" {
		version = ""
	}
	if kind == "K" {
		kind = ""
	}
	switch {
	case kind != "":
	case ua.Tablet:
		kind = "Tablet"
	case ua.Mobile:
		kind = "Phone"
	}
	var parts []string
	for _, p := range []string{ua.Name, ua.OS, kind} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return device{name: strings.Join(parts, " · "), os: strings.TrimSpace(ua.OS + " " + version)}
}

// titleCase is a maker's name as it is written: Android gives some in lower case ("google").
func titleCase(s string) string {
	if s == "" || strings.ToUpper(s) == s || strings.ToLower(s) != s {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// appleModels names Apple's model identifiers, for the devices recent enough to run the apps;
// one not here is shown as it is.
var appleModels = map[string]string{
	"iPhone10,1": "iPhone 8", "iPhone10,4": "iPhone 8",
	"iPhone10,2": "iPhone 8 Plus", "iPhone10,5": "iPhone 8 Plus",
	"iPhone10,3": "iPhone X", "iPhone10,6": "iPhone X",
	"iPhone11,2": "iPhone XS", "iPhone11,4": "iPhone XS Max", "iPhone11,6": "iPhone XS Max", "iPhone11,8": "iPhone XR",
	"iPhone12,1": "iPhone 11", "iPhone12,3": "iPhone 11 Pro", "iPhone12,5": "iPhone 11 Pro Max", "iPhone12,8": "iPhone SE (2nd generation)",
	"iPhone13,1": "iPhone 12 mini", "iPhone13,2": "iPhone 12", "iPhone13,3": "iPhone 12 Pro", "iPhone13,4": "iPhone 12 Pro Max",
	"iPhone14,4": "iPhone 13 mini", "iPhone14,5": "iPhone 13", "iPhone14,2": "iPhone 13 Pro", "iPhone14,3": "iPhone 13 Pro Max",
	"iPhone14,6": "iPhone SE (3rd generation)", "iPhone14,7": "iPhone 14", "iPhone14,8": "iPhone 14 Plus",
	"iPhone15,2": "iPhone 14 Pro", "iPhone15,3": "iPhone 14 Pro Max", "iPhone15,4": "iPhone 15", "iPhone15,5": "iPhone 15 Plus",
	"iPhone16,1": "iPhone 15 Pro", "iPhone16,2": "iPhone 15 Pro Max",
	"iPhone17,1": "iPhone 16 Pro", "iPhone17,2": "iPhone 16 Pro Max", "iPhone17,3": "iPhone 16", "iPhone17,4": "iPhone 16 Plus", "iPhone17,5": "iPhone 16e",
	"iPhone18,1": "iPhone 17 Pro", "iPhone18,2": "iPhone 17 Pro Max", "iPhone18,3": "iPhone 17", "iPhone18,4": "iPhone Air",

	"iPad11,1": "iPad mini (5th generation)", "iPad11,2": "iPad mini (5th generation)",
	"iPad11,3": "iPad Air (3rd generation)", "iPad11,4": "iPad Air (3rd generation)",
	"iPad11,6": "iPad (8th generation)", "iPad11,7": "iPad (8th generation)",
	"iPad12,1": "iPad (9th generation)", "iPad12,2": "iPad (9th generation)",
	"iPad13,1": "iPad Air (4th generation)", "iPad13,2": "iPad Air (4th generation)",
	"iPad13,4": "iPad Pro 11-inch (3rd generation)", "iPad13,5": "iPad Pro 11-inch (3rd generation)", "iPad13,6": "iPad Pro 11-inch (3rd generation)", "iPad13,7": "iPad Pro 11-inch (3rd generation)",
	"iPad13,8": "iPad Pro 12.9-inch (5th generation)", "iPad13,9": "iPad Pro 12.9-inch (5th generation)", "iPad13,10": "iPad Pro 12.9-inch (5th generation)", "iPad13,11": "iPad Pro 12.9-inch (5th generation)",
	"iPad13,16": "iPad Air (5th generation)", "iPad13,17": "iPad Air (5th generation)",
	"iPad13,18": "iPad (10th generation)", "iPad13,19": "iPad (10th generation)",
	"iPad14,1": "iPad mini (6th generation)", "iPad14,2": "iPad mini (6th generation)",
	"iPad14,3": "iPad Pro 11-inch (4th generation)", "iPad14,4": "iPad Pro 11-inch (4th generation)",
	"iPad14,5": "iPad Pro 12.9-inch (6th generation)", "iPad14,6": "iPad Pro 12.9-inch (6th generation)",
	"iPad14,8": "iPad Air 11-inch (M2)", "iPad14,9": "iPad Air 11-inch (M2)",
	"iPad14,10": "iPad Air 13-inch (M2)", "iPad14,11": "iPad Air 13-inch (M2)",
	"iPad15,3": "iPad Air 11-inch (M3)", "iPad15,4": "iPad Air 11-inch (M3)",
	"iPad15,5": "iPad Air 13-inch (M3)", "iPad15,6": "iPad Air 13-inch (M3)",
	"iPad15,7": "iPad (A16)", "iPad15,8": "iPad (A16)",
	"iPad16,1": "iPad mini (A17 Pro)", "iPad16,2": "iPad mini (A17 Pro)",
	"iPad16,3": "iPad Pro 11-inch (M4)", "iPad16,4": "iPad Pro 11-inch (M4)",
	"iPad16,5": "iPad Pro 13-inch (M4)", "iPad16,6": "iPad Pro 13-inch (M4)",

	"MacBookAir10,1": "MacBook Air (M1, 2020)", "MacBookPro17,1": "MacBook Pro (13-inch, M1, 2020)",
	"Macmini9,1": "Mac mini (M1, 2020)", "iMac21,1": "iMac (24-inch, M1, 2021)", "iMac21,2": "iMac (24-inch, M1, 2021)",
	"MacBookPro18,1": "MacBook Pro (16-inch, 2021)", "MacBookPro18,2": "MacBook Pro (16-inch, 2021)",
	"MacBookPro18,3": "MacBook Pro (14-inch, 2021)", "MacBookPro18,4": "MacBook Pro (14-inch, 2021)",
	"Mac13,1": "Mac Studio (2022)", "Mac13,2": "Mac Studio (2022)",
	"Mac14,2": "MacBook Air (M2, 2022)", "Mac14,7": "MacBook Pro (13-inch, M2, 2022)",
	"Mac14,3": "Mac mini (2023)", "Mac14,12": "Mac mini (2023)",
	"Mac14,5": "MacBook Pro (14-inch, 2023)", "Mac14,9": "MacBook Pro (14-inch, 2023)",
	"Mac14,6": "MacBook Pro (16-inch, 2023)", "Mac14,10": "MacBook Pro (16-inch, 2023)",
	"Mac14,15": "MacBook Air (15-inch, M2, 2023)", "Mac14,13": "Mac Studio (2023)", "Mac14,14": "Mac Studio (2023)", "Mac14,8": "Mac Pro (2023)",
	"Mac15,3": "MacBook Pro (14-inch, M3, Nov 2023)", "Mac15,4": "iMac (24-inch, M3, 2023)", "Mac15,5": "iMac (24-inch, M3, 2023)",
	"Mac15,6": "MacBook Pro (14-inch, Nov 2023)", "Mac15,8": "MacBook Pro (14-inch, Nov 2023)", "Mac15,10": "MacBook Pro (14-inch, Nov 2023)",
	"Mac15,7": "MacBook Pro (16-inch, Nov 2023)", "Mac15,9": "MacBook Pro (16-inch, Nov 2023)", "Mac15,11": "MacBook Pro (16-inch, Nov 2023)",
	"Mac15,12": "MacBook Air (13-inch, M3, 2024)", "Mac15,13": "MacBook Air (15-inch, M3, 2024)", "Mac15,14": "Mac Studio (2025)",
	"Mac16,1": "MacBook Pro (14-inch, M4, 2024)", "Mac16,6": "MacBook Pro (14-inch, 2024)", "Mac16,8": "MacBook Pro (14-inch, 2024)",
	"Mac16,5": "MacBook Pro (16-inch, 2024)", "Mac16,7": "MacBook Pro (16-inch, 2024)",
	"Mac16,2": "iMac (24-inch, 2024)", "Mac16,3": "iMac (24-inch, 2024)",
	"Mac16,10": "Mac mini (2024)", "Mac16,11": "Mac mini (2024)",
	"Mac16,12": "MacBook Air (13-inch, M4, 2025)", "Mac16,13": "MacBook Air (15-inch, M4, 2025)", "Mac16,9": "Mac Studio (2025)",
}
