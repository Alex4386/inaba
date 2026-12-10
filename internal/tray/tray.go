// Package tray is the host's icon in Windows' notification area, as the Mac app has its menu
// bar item: the host's state, and its web UI, log, update, restart and quit at hand, and in a
// submenu of its own the desktop helper's state and its install, update and uninstall. The icon is
// shown only where someone is signed in and nothing else shows the host (tray_windows.go). It is
// also what asks the person at the machine about the desktop helper (desktophelper.SetAsker).
//
// It is drawn with fyne.io/systray, which is plain Go on Windows, so the build stays CGO_ENABLED=0;
// Shell_NotifyIcon by hand would be its hidden window, message loop and menus written again.
package tray

import (
	"fmt"
	"net/url"
	"strings"
	"unicode/utf16"

	"github.com/Alex4386/inaba/internal/desktophelper"
)

// Options are what the icon shows and does.
type Options struct {
	// Server is the inaba-server's URL; empty uses the saved sign-in's.
	Server string
	// DataPath is the host's database, beside which its sign-in is.
	DataPath string
	// Socket is the host's control socket, for an update and a restart.
	Socket string
	// LogFile is where the log goes, "" when it goes to the terminal.
	LogFile string
	// Off is --no-tray.
	Off bool
	// Quit stops the host as Ctrl+C would.
	Quit func()
}

// State is the host's link to the server.
type State int

const (
	Connecting State = iota
	Connected
	// Disconnected is a link that dropped; the host keeps trying.
	Disconnected
)

// Wanted is whether to show the icon. It is shown only when the log goes to a file, as ezmode's task
// runs the host, since in a terminal the terminal is the host's window and Ctrl+C stops it; and not
// in session 0, where services run and no one sees a notification area.
func Wanted(sessionID uint32, logFile string, off bool) bool {
	return !off && logFile != "" && sessionID != 0
}

// Texts are the menu's words in one language.
type Texts struct {
	Connecting, Connected, Disconnected string
	OpenWebUI, OpenLogFolder            string
	// CheckNightly is CheckUpdates for a nightly build, fetched with the person's gh sign-in.
	CheckUpdates, CheckNightly, Checking string
	// UpToDate and UpdateTo are followed by a version.
	UpToDate, UpdateTo, Updating, UpdateFailed string
	Restart, Quit                              string
	// AskRestart and AskUpdate take the host's name (%s); Ends follows either, as the Mac app asks.
	AskRestart, AskUpdate, Ends string

	// Helper is the desktop helper's submenu, HelperAttention the same when an update waits.
	Helper, HelperAttention string
	// The submenu's first line, its state; HelperUpdate takes the installed and the new version.
	HelperNotInstalled, HelperStopped, HelperRunning, HelperUpdate, HelperOther string
	InstallHelper, UpdateHelper, UninstallHelper                                string
	// HelperIs says what the helper is, in the questions before installing or updating it; AskUpdateHelper takes the
	// two versions, and Remembered follows it when inaba asks unprompted. Afar comes first in a question asked from
	// inaba rather than from this menu.
	AskInstallHelper, AskUpdateHelper, AskUninstallHelper, HelperIs, Remembered, Afar string
	// HelperFailed takes why.
	HelperFailed string
}

var texts = map[string]Texts{
	"en": {
		Connecting: "connecting", Connected: "connected", Disconnected: "disconnected, retrying",
		OpenWebUI: "Open Web UI", OpenLogFolder: "Open Log Folder",
		CheckUpdates: "Check for Updates", CheckNightly: "Check for Updates (uses your gh sign-in)", Checking: "Checking for updates…",
		UpToDate: "Up to date: ", UpdateTo: "Update now to ", Updating: "Updating…", UpdateFailed: "Update failed (see the log); try again",
		Restart: "Restart", Quit: "Quit",
		AskRestart: "Restart %s?", AskUpdate: "Update %s? It fetches the newest build and restarts onto it.",
		Ends:   "Turns that are running on it will end, for everyone using it.",
		Helper: "Desktop Helper", HelperAttention: "Desktop Helper — Update Available",
		HelperNotInstalled: "Desktop helper: not installed", HelperStopped: "Desktop helper: installed, not running",
		HelperRunning: "Desktop helper: running", HelperUpdate: "Desktop helper: update available (%s → %s)",
		HelperOther:   "Desktop helper: installed for another user",
		InstallHelper: "Install Desktop Helper…", UpdateHelper: "Update Desktop Helper…", UninstallHelper: "Uninstall Desktop Helper…",
		AskInstallHelper: "Install the desktop helper?", AskUpdateHelper: "Update the desktop helper from %s to %s?",
		AskUninstallHelper: "Uninstall the desktop helper? inaba will no longer show or drive the lock screen, UAC prompts and windows run as administrator.\n\nWindows will ask for administrator permission.",
		HelperIs:           "The desktop helper (inaba-desktop-helper) is a Windows service run as SYSTEM. It lets inaba show and drive this PC's lock screen, UAC prompts, the Ctrl+Alt+Del screen and windows run as administrator. Whoever drives this desktop from inaba, people and agents allowed to use it, can then answer UAC prompts: when you are an administrator of this PC, so are they. Passwords typed there pass through inaba.\n\nWindows will ask for administrator permission.",
		Remembered:         "If you say No, inaba will not ask again for this version; Update Desktop Helper… in the inaba icon's menu still does it.",
		Afar:               "Someone using this host in inaba asks for this; it was not chosen in this PC's menu.",
		HelperFailed:       "The desktop helper was not changed: %s",
	},
	"ko": {
		Connecting: "연결 중", Connected: "연결됨", Disconnected: "연결 끊김, 다시 시도 중",
		OpenWebUI: "웹 UI 열기", OpenLogFolder: "로그 폴더 열기",
		CheckUpdates: "업데이트 확인", CheckNightly: "업데이트 확인 (gh 로그인 사용)", Checking: "업데이트 확인 중…",
		UpToDate: "최신 버전: ", UpdateTo: "지금 업데이트: ", Updating: "업데이트 중…", UpdateFailed: "업데이트 실패 (로그 참고), 다시 시도",
		Restart: "다시 시작", Quit: "종료",
		AskRestart: "%s을(를) 다시 시작할까요?", AskUpdate: "%s을(를) 업데이트할까요? 최신 빌드를 받아 그 빌드로 다시 시작합니다.",
		Ends:   "이 호스트를 쓰는 모든 사람의 실행 중인 턴이 끝납니다.",
		Helper: "데스크톱 도우미", HelperAttention: "데스크톱 도우미 — 업데이트 있음",
		HelperNotInstalled: "데스크톱 도우미: 설치 안 됨", HelperStopped: "데스크톱 도우미: 설치됨, 실행 중 아님",
		HelperRunning: "데스크톱 도우미: 실행 중", HelperUpdate: "데스크톱 도우미: 업데이트 있음 (%s → %s)",
		HelperOther:   "데스크톱 도우미: 다른 사용자용으로 설치됨",
		InstallHelper: "데스크톱 도우미 설치…", UpdateHelper: "데스크톱 도우미 업데이트…", UninstallHelper: "데스크톱 도우미 제거…",
		AskInstallHelper: "데스크톱 도우미를 설치할까요?", AskUpdateHelper: "데스크톱 도우미를 %s에서 %s(으)로 업데이트할까요?",
		AskUninstallHelper: "데스크톱 도우미를 제거할까요? inaba에서 잠금 화면, UAC 확인 창, 관리자 권한으로 실행된 창을 더 이상 보거나 조작할 수 없습니다.\n\nWindows가 관리자 권한을 요청합니다.",
		HelperIs:           "데스크톱 도우미(inaba-desktop-helper)는 SYSTEM으로 실행되는 Windows 서비스입니다. inaba에서 이 PC의 잠금 화면, UAC 확인 창, Ctrl+Alt+Del 화면과 관리자 권한으로 실행된 창을 보고 조작할 수 있게 합니다. 이후 inaba에서 이 데스크톱을 조작하는 누구나(사람, 그리고 데스크톱을 쓰도록 허용된 에이전트)가 UAC 확인 창에 응답할 수 있습니다. 당신이 이 PC의 관리자라면 그들도 관리자가 됩니다. 그곳에 입력하는 비밀번호는 inaba를 거칩니다.\n\nWindows가 관리자 권한을 요청합니다.",
		Remembered:         "아니요를 누르면 이 버전에 대해서는 다시 묻지 않습니다. inaba 아이콘 메뉴의 데스크톱 도우미 업데이트…로 언제든 할 수 있습니다.",
		Afar:               "inaba에서 이 호스트를 쓰는 누군가가 요청한 것입니다. 이 PC의 메뉴에서 고른 것이 아닙니다.",
		HelperFailed:       "데스크톱 도우미가 바뀌지 않았습니다: %s",
	},
	"ja": {
		Connecting: "接続中", Connected: "接続済み", Disconnected: "切断、再試行中",
		OpenWebUI: "Web UI を開く", OpenLogFolder: "ログフォルダーを開く",
		CheckUpdates: "アップデートを確認", CheckNightly: "アップデートを確認（gh のサインインを使用）", Checking: "アップデートを確認中…",
		UpToDate: "最新です: ", UpdateTo: "今すぐアップデート: ", Updating: "アップデート中…", UpdateFailed: "アップデートに失敗（ログを参照）、再試行",
		Restart: "再起動", Quit: "終了",
		AskRestart: "%sを再起動しますか？", AskUpdate: "%sをアップデートしますか？最新のビルドを取得して、それで再起動します。",
		Ends:   "このホストで実行中のターンは、使っている全員分が終了します。",
		Helper: "デスクトップヘルパー", HelperAttention: "デスクトップヘルパー — アップデートあり",
		HelperNotInstalled: "デスクトップヘルパー: 未インストール", HelperStopped: "デスクトップヘルパー: インストール済み、停止中",
		HelperRunning: "デスクトップヘルパー: 実行中", HelperUpdate: "デスクトップヘルパー: アップデートあり（%s → %s）",
		HelperOther:   "デスクトップヘルパー: 別のユーザー用にインストール済み",
		InstallHelper: "デスクトップヘルパーをインストール…", UpdateHelper: "デスクトップヘルパーをアップデート…", UninstallHelper: "デスクトップヘルパーをアンインストール…",
		AskInstallHelper: "デスクトップヘルパーをインストールしますか？", AskUpdateHelper: "デスクトップヘルパーを %s から %s にアップデートしますか？",
		AskUninstallHelper: "デスクトップヘルパーをアンインストールしますか？inaba からロック画面、UAC の確認画面、管理者として実行されたウィンドウを表示・操作できなくなります。\n\nWindows が管理者の許可を求めます。",
		HelperIs:           "デスクトップヘルパー（inaba-desktop-helper）は SYSTEM として動く Windows サービスです。inaba からこの PC のロック画面、UAC の確認画面、Ctrl+Alt+Del の画面、管理者として実行されたウィンドウを表示・操作できるようにします。以後、inaba からこのデスクトップを操作する人と、デスクトップの使用を許可されたエージェントは誰でも UAC の確認に答えられます。あなたがこの PC の管理者なら、その人たちも管理者になります。そこで入力するパスワードは inaba を通ります。\n\nWindows が管理者の許可を求めます。",
		Remembered:         "「いいえ」を選ぶと、このバージョンについては再び確認しません。inaba アイコンのメニューの「デスクトップヘルパーをアップデート…」からいつでも行えます。",
		Afar:               "inaba でこのホストを使っている人からの依頼です。この PC のメニューで選ばれたものではありません。",
		HelperFailed:       "デスクトップヘルパーは変更されませんでした: %s",
	},
}

// TextsFor is the menu's words for a Windows language id (GetUserDefaultUILanguage), English
// unless its primary language is Korean or Japanese.
func TextsFor(langID uint16) Texts {
	switch langID & 0x3ff {
	case 0x12:
		return texts["ko"]
	case 0x11:
		return texts["ja"]
	}
	return texts["en"]
}

func (t Texts) state(s State) string {
	switch s {
	case Connected:
		return t.Connected
	case Disconnected:
		return t.Disconnected
	}
	return t.Connecting
}

// Tooltip is "inaba — host — state", cut to the 127 UTF-16 units the notification area keeps.
func Tooltip(host string, s State, t Texts) string {
	tip := utf16.Encode([]rune("inaba — " + host + " — " + t.state(s)))
	if len(tip) > 127 {
		tip = tip[:127]
		// A pair's first half without its second is not kept.
		if tip[126] >= 0xd800 && tip[126] < 0xdc00 {
			tip = tip[:126]
		}
	}
	return string(utf16.Decode(tip))
}

// Page is the web UI's page for the host, or its front page when the host's id is not known.
func Page(server, hostID string) string {
	page := strings.TrimSuffix(server, "/") + "/ui/"
	if hostID != "" {
		page += "hosts/" + url.PathEscape(hostID)
	}
	return page
}

// helperMenu is the Desktop Helper submenu as st makes it: its title at the top level, its first line (the state), and
// whether it offers install, update and uninstall. A helper whose state is not known has no submenu: title is "".
func helperMenu(st desktophelper.Status, t Texts) (title, line string, offers [3]bool) {
	title = t.Helper
	switch st.State {
	case desktophelper.Unknown:
		return "", "", offers
	case desktophelper.NotInstalled:
		line = t.HelperNotInstalled
	case desktophelper.Stopped:
		line = t.HelperStopped
	case desktophelper.Running:
		line = t.HelperRunning
	case desktophelper.OtherUser:
		line = t.HelperOther
	}
	if st.Version != "" {
		line += " (" + st.Version + ")"
	}
	if u := st.Update(); u != "" {
		title, line = t.HelperAttention, fmt.Sprintf(t.HelperUpdate, st.Version, u)
	}
	for i, a := range []desktophelper.Action{desktophelper.Install, desktophelper.Update, desktophelper.Remove} {
		offers[i] = desktophelper.Offers(st, a)
	}
	return title, line, offers
}

// helperQuestion is what the person at the machine is asked before a is done to the helper as st is: from afar when
// asked from inaba, not from the menu; unprompted when inaba asks by itself, after it updated, which a No ends for
// that version.
func helperQuestion(a desktophelper.Action, st desktophelper.Status, t Texts, afar, unprompted bool) string {
	var q string
	switch a {
	case desktophelper.Install:
		q = t.AskInstallHelper + "\n\n" + t.HelperIs
	case desktophelper.Update:
		q = fmt.Sprintf(t.AskUpdateHelper, st.Version, st.Update()) + "\n\n" + t.HelperIs
		if unprompted {
			q += "\n\n" + t.Remembered
		}
	default:
		q = t.AskUninstallHelper
	}
	if afar {
		q = t.Afar + "\n\n" + q
	}
	return q
}

// offerUpdate is whether inaba asks by itself to update the helper: there is an update, and it is not the version the
// person said no to (declined).
func offerUpdate(st desktophelper.Status, declined string) bool {
	u := st.Update()
	return u != "" && u != declined
}
