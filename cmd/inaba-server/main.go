// inaba-server is the control server: users sign in to it, hosts connect to it,
// and it relays API calls to them.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/spf13/cobra"

	"github.com/Alex4386/inaba/internal/config"
	"github.com/Alex4386/inaba/internal/control"
	"github.com/Alex4386/inaba/internal/ezmode"
	"github.com/Alex4386/inaba/internal/geoip"
	"github.com/Alex4386/inaba/internal/pushrelay"
	"github.com/Alex4386/inaba/internal/server"
	"github.com/Alex4386/inaba/internal/version"
)

func main() {
	root := &cobra.Command{
		Use:           "inaba-server",
		Short:         "The inaba control server",
		Version:       version.String(),
		SilenceUsage:  true,
		SilenceErrors: true,
		// Every command needs the database and socket, so settings load before any of them runs.
		PersistentPreRunE: func(cmd *cobra.Command, _ []string) error { return loadSettings(cmd) },
	}
	f := root.PersistentFlags()
	f.StringVar(&configFlag, "config", "", "JSON or YAML settings file read last, over the others found (default: $INABA_CONFIG; see the README)")
	f.String("data", "", "SQLite file that stores users, hosts and tokens (default: see the README)")
	f.String("socket", "", "control socket the server listens on and the other commands talk to (default: see the README)")
	root.AddCommand(serveCommand(), userCommand(), hostCommand(), tokenCommand(), housekeepingCommand(), updateCommand(), ezmodeCommand())
	if err := root.Execute(); err != nil {
		slog.Error(err.Error())
		os.Exit(1)
	}
}

// settings is everything the server reads from its file, environment and flags.
type settings struct {
	Listen     string   `koanf:"listen"`
	PublicURL  string   `koanf:"public_url"`
	Data       string   `koanf:"data"`
	Socket     string   `koanf:"socket"`
	ICEURLs    []string `koanf:"ice_urls"`
	STUNEnable bool     `koanf:"stun_enable"`
	STUNListen string   `koanf:"stun_listen"`
	// TrustedProxies are CIDRs or single addresses, parsed into trustedProxies.
	TrustedProxies []string `koanf:"trusted_proxies"`
	FrameAncestors []string `koanf:"frame_ancestors"`
	NotifyPrivate  bool     `koanf:"notify_private"`
	OIDC           struct {
		Issuer         string            `koanf:"issuer"`
		ClientID       string            `koanf:"client_id"`
		ClientSecret   string            `koanf:"client_secret"`
		Name           string            `koanf:"name"`
		Scopes         []string          `koanf:"scopes"`
		ExtraParams    map[string]string `koanf:"extra_params"`
		AllowedDomains []string          `koanf:"allowed_domains"`
		AllowedUsers   []string          `koanf:"allowed_users"`
		AllowedGroups  []string          `koanf:"allowed_groups"`
		GroupsClaim    string            `koanf:"groups_claim"`
		// EmailVerifiedRequired defaults to true here, where the default is explicit;
		// server.Config takes its inverse so a zero Config stays strict.
		EmailVerifiedRequired bool     `koanf:"email_verified_required"`
		AdminGroups           []string `koanf:"admin_groups"`
	} `koanf:"oidc"`
	Push struct {
		Relay struct {
			// Enable forwards the apps' notifications to the push relay each device names, signed by
			// this server; off, the apps get none.
			Enable bool `koanf:"enable"`
			// Allow, when set, are the only relays devices may name (by origin), and these may be plain
			// http or on the server's own network, as a relay on the same LAN is. Empty: any https relay
			// outside the server's network.
			Allow []string `koanf:"allow"`
			// Serve runs a push relay here, for whoever builds the apps and holds their push credentials.
			Serve struct {
				Enable bool   `koanf:"enable"`
				Listen string `koanf:"listen"`
				// Key and Credentials are each the key itself or the path of its file.
				APNs struct {
					Key   string `koanf:"key"`
					KeyID string `koanf:"key_id"`
					Team  string `koanf:"team_id"`
					Topic string `koanf:"topic"`
					// VoIPApps are bundle ids of apps from the key's team the relay may wake with a
					// VoIP (PushKit) push for a call, topic <id>.voip.
					VoIPApps []string `koanf:"voip_apps"`
				} `koanf:"apns"`
				FCM struct {
					Credentials string `koanf:"credentials"`
				} `koanf:"fcm"`
			} `koanf:"serve"`
		} `koanf:"relay"`
	} `koanf:"push"`
	GeoIP struct {
		// MaxMind is the account GeoIP may download MaxMind's database with; license_key is a secret.
		MaxMind struct {
			AccountID  string `koanf:"account_id"`
			LicenseKey string `koanf:"license_key"`
			Edition    string `koanf:"edition"`
			URL        string `koanf:"url"`
		} `koanf:"maxmind"`
	} `koanf:"geoip"`
}

// lists are the settings the environment gives as comma-separated lists.
var lists = map[string]bool{
	"ice_urls": true, "trusted_proxies": true, "frame_ancestors": true,
	"push.relay.allow": true, "push.relay.serve.apns.voip_apps": true, "oidc.scopes": true, "oidc.allowed_domains": true, "oidc.allowed_users": true, "oidc.allowed_groups": true, "oidc.admin_groups": true,
}

// flagKeys maps each flag to the setting it overrides.
var flagKeys = map[string]string{
	"data": "data", "socket": "socket", "listen": "listen", "public-url": "public_url", "ice-url": "ice_urls", "stun-enable": "stun_enable", "stun-listen": "stun_listen",
	"trusted-proxy": "trusted_proxies", "frame-ancestor": "frame_ancestors", "notify-private": "notify_private",
	"oidc-issuer": "oidc.issuer", "oidc-client-id": "oidc.client_id", "oidc-client-secret": "oidc.client_secret", "oidc-name": "oidc.name",
	"oidc-scope": "oidc.scopes", "oidc-extra-param": "oidc.extra_params", "oidc-allowed-domain": "oidc.allowed_domains",
	"oidc-allowed-user": "oidc.allowed_users", "oidc-allowed-group": "oidc.allowed_groups", "oidc-groups-claim": "oidc.groups_claim",
	"oidc-email-verified-required": "oidc.email_verified_required", "oidc-admin-group": "oidc.admin_groups",
	"push-relay": "push.relay.enable", "push-relay-allow": "push.relay.allow", "push-relay-serve": "push.relay.serve.enable", "push-relay-listen": "push.relay.serve.listen",
	"push-apns-key": "push.relay.serve.apns.key", "push-apns-key-id": "push.relay.serve.apns.key_id", "push-apns-team-id": "push.relay.serve.apns.team_id",
	"push-apns-topic": "push.relay.serve.apns.topic", "push-apns-voip-app": "push.relay.serve.apns.voip_apps", "push-fcm-credentials": "push.relay.serve.fcm.credentials",
}

var (
	configFlag string
	cfg        settings
	// trustedProxies is cfg.TrustedProxies parsed.
	trustedProxies []netip.Prefix
	// settingsRead are the settings files that existed, logged at startup.
	settingsRead []string
	// dataPath is the database every command works on.
	dataPath string
	// socketFile is where the admin commands ask the running server; they work on
	// the database themselves only when no server is running.
	socketFile string
)

func socketPath() string { return socketFile }

// defaults are the settings nothing else gives; serve's flags show them as theirs.
var defaults = func() settings {
	d := settings{Listen: ":8080", STUNListen: ":3478"}
	d.Push.Relay.Serve.Listen, d.Push.Relay.Serve.APNs.Topic = ":8081", "me.alex4386.inaba.yoke"
	d.OIDC.Name = "SSO"
	d.OIDC.EmailVerifiedRequired = true
	d.GeoIP.MaxMind.Edition = "GeoLite2-City"
	return d
}()

// loadSettings fills cfg, dataPath and socketFile: defaults < file < systemd
// credential < INABA_ environment < flags given on the command line.
func loadSettings(cmd *cobra.Command) error {
	files, err := config.Server.Files(configFlag)
	if err != nil {
		return err
	}
	settingsRead, err = config.Load(defaults, config.Options{
		Files:       files,
		Secrets:     []string{"oidc.client_secret", "push.relay.serve.apns.key", "push.relay.serve.fcm.credentials", "geoip.maxmind.license_key"},
		Lists:       lists,
		Sections:    []string{"oidc"},
		Credentials: map[string]string{"oidc_client_secret": "oidc.client_secret", "push_apns_key": "push.relay.serve.apns.key", "push_fcm_credentials": "push.relay.serve.fcm.credentials", "geoip_maxmind_license_key": "geoip.maxmind.license_key"},
		Overrides:   config.FlagOverrides(cmd.Flags(), flagKeys),
	}, &cfg)
	if err != nil {
		return err
	}
	if cfg.PublicURL != "" {
		if u, err := url.Parse(cfg.PublicURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("public_url %q is not an http(s) URL", cfg.PublicURL)
		}
	}
	if cfg.OIDC.Issuer != "" && cfg.OIDC.ClientID == "" {
		return errors.New("OIDC sign-in needs oidc.client_id as well as oidc.issuer")
	}
	for _, a := range cfg.Push.Relay.Allow {
		if u, err := url.Parse(a); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			return fmt.Errorf("push.relay.allow %q is not an http(s) URL", a)
		}
	}
	if sv := cfg.Push.Relay.Serve; sv.Enable {
		switch {
		case sv.Listen == "":
			return errors.New("push.relay.serve.enable needs push.relay.serve.listen")
		case sv.APNs.Key == "" && sv.FCM.Credentials == "":
			return errors.New("push.relay.serve.enable needs push.relay.serve.apns.key (for the iOS app) or push.relay.serve.fcm.credentials (for the Android app)")
		case sv.APNs.Key != "" && (sv.APNs.KeyID == "" || sv.APNs.Team == "" || sv.APNs.Topic == ""):
			return errors.New("push.relay.serve.apns.key needs its key_id, team_id and topic too")
		}
		for _, id := range sv.APNs.VoIPApps {
			if !bundleID.MatchString(id) {
				return fmt.Errorf("push.relay.serve.apns.voip_apps %q is not a bundle id", id)
			}
		}
	}
	if m := cfg.GeoIP.MaxMind; m.AccountID != "" || m.LicenseKey != "" {
		switch {
		case m.AccountID == "" || m.LicenseKey == "":
			return errors.New("geoip.maxmind needs both account_id and license_key")
		case !maxmindEdition.MatchString(m.Edition):
			return fmt.Errorf("geoip.maxmind.edition %q is not a MaxMind edition, such as GeoLite2-City", m.Edition)
		}
		// The licence key goes wherever url points, so only over HTTPS.
		if u, err := url.Parse(m.URL); m.URL != "" && (err != nil || u.Scheme != "https" || u.Host == "") {
			return fmt.Errorf("geoip.maxmind.url %q is not an https URL", m.URL)
		}
	}
	if trustedProxies, err = parseProxies(cfg.TrustedProxies); err != nil {
		return err
	}
	dataPath = cmp.Or(cfg.Data, config.Server.DataPath())
	socketFile = cmp.Or(cfg.Socket, config.SocketPath(dataPath))
	return nil
}

// maxmindEdition is an edition ID as MaxMind names them (GeoLite2-City, GeoIP2-Country), which
// goes into the download URL and a file name.
var maxmindEdition = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)

// bundleID is an Apple bundle id, which the relay's VoIP topics are made from.
var bundleID = regexp.MustCompile(`^[A-Za-z0-9-]+(\.[A-Za-z0-9-]+)+$`)

// parseProxies reads trusted_proxies: CIDRs, or single addresses meaning just that one.
func parseProxies(list []string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range list {
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil {
				return nil, fmt.Errorf("trusted_proxies %q is neither a CIDR nor an IP address", s)
			}
			p = netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen())
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// pushRelay makes the push relay from push.relay.serve, its key for handles kept in srv's store.
func pushRelay(ctx context.Context, srv *server.Server) (http.Handler, error) {
	sv := cfg.Push.Relay.Serve
	apns, err := keyOrFile(sv.APNs.Key, "push.relay.serve.apns.key")
	if err != nil {
		return nil, err
	}
	fcm, err := keyOrFile(sv.FCM.Credentials, "push.relay.serve.fcm.credentials")
	if err != nil {
		return nil, err
	}
	secret, err := srv.PushRelaySecret()
	if err != nil {
		return nil, err
	}
	return pushrelay.New(ctx, pushrelay.Config{APNsKey: apns, KeyID: sv.APNs.KeyID, TeamID: sv.APNs.Team, Topic: sv.APNs.Topic, VoIPApps: sv.APNs.VoIPApps, FCMCredentials: fcm, Secret: secret})
}

// keyOrFile is a key given as itself (a PEM block, or JSON) or as the path of its file.
func keyOrFile(v, setting string) ([]byte, error) {
	v = strings.TrimSpace(v)
	if v == "" || strings.HasPrefix(v, "-----BEGIN") || strings.HasPrefix(v, "{") {
		return []byte(v), nil
	}
	b, err := os.ReadFile(v)
	if err != nil {
		return nil, fmt.Errorf("%s is neither the key nor a file that can be read: %w", setting, err)
	}
	return b, nil
}

// publicSTUN is advertised when ice_urls is not set and the built-in STUN server is off.
const publicSTUN = "stun:stun.cloudflare.com:3478"

// iceURLs is what browsers and hosts are told to use: the configured servers as they are,
// else only the built-in one if it is on (stunListen is not empty), else publicSTUN. The
// built-in one can be advertised only under a public name, so without one there is none.
func iceURLs(configured []string, publicURL, stunListen string) []string {
	if len(configured) > 0 {
		return configured
	}
	if stunListen == "" {
		return []string{publicSTUN}
	}
	u, err := url.Parse(publicURL)
	if err != nil || u.Hostname() == "" {
		return nil
	}
	_, port, _ := net.SplitHostPort(stunListen)
	return []string{"stun:" + net.JoinHostPort(u.Hostname(), port)}
}

// ezmodeCommand runs the server in the background; see internal/ezmode.
func ezmodeCommand() *cobra.Command { return ezmode.Command(ezmodeSpec) }

func ezmodeSpec() ezmode.Spec {
	user, _ := config.Server.UserFile()
	return ezmode.Spec{
		Name: "inaba-server", Noun: "the server", Sub: "serve",
		Socket: socketPath(), Dir: filepath.Dir(dataPath),
		SettingsFile: user, EnvFile: filepath.Join(filepath.Dir(user), "server.env"),
		Notes: func(args []string) []string {
			notes := []string{"The first time it starts, its log has a one-time link for making the first admin."}
			if cfg.PublicURL == "" && !slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "--public-url") }) {
				notes = append(notes, "public_url is not set, so passkeys and sign-in links will be sad: set it in "+user+", or pass -- --public-url https://… and run this again.")
			}
			return notes
		},
	}
}

func serveCommand() *cobra.Command {
	var logTo func() error
	var whileStdin bool
	cmd := &cobra.Command{
		Use:   "serve",
		Short: "Serve the web UI and API, and accept hosts",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if err := logTo(); err != nil {
				return err
			}
			listen, stunListen := cfg.Listen, cfg.STUNListen
			if !cfg.STUNEnable {
				stunListen = ""
			} else if stunListen == "" {
				return errors.New("stun_enable needs stun_listen")
			}
			slog.Info("settings", "files", settingsRead)
			o := cfg.OIDC
			srvCfg := server.Config{DataPath: dataPath, PublicURL: cfg.PublicURL, ICEURLs: cfg.ICEURLs,
				TrustedProxies: trustedProxies, FrameAncestors: cfg.FrameAncestors, NotifyPrivate: cfg.NotifyPrivate,
				OIDC: server.OIDCConfig{Issuer: o.Issuer, ClientID: o.ClientID, ClientSecret: o.ClientSecret, Name: o.Name,
					Scopes: o.Scopes, ExtraParams: o.ExtraParams, AllowedDomains: o.AllowedDomains, AllowedUsers: o.AllowedUsers,
					AllowedGroups: o.AllowedGroups, GroupsClaim: o.GroupsClaim, AllowUnverifiedEmail: !o.EmailVerifiedRequired, AdminGroups: o.AdminGroups}}
			if stunListen != "" {
				conn, err := net.ListenPacket("udp", stunListen)
				if err != nil {
					return err
				}
				go server.ServeSTUN(conn)
			}
			srvCfg.ICEURLs = iceURLs(cfg.ICEURLs, cfg.PublicURL, stunListen)
			if len(srvCfg.ICEURLs) == 0 {
				slog.Warn("the built-in STUN server is on but not offered to anyone; set public_url, or ice_urls")
			}
			srvCfg.PushRelay, srvCfg.PushRelays = cfg.Push.Relay.Enable, cfg.Push.Relay.Allow
			if m := cfg.GeoIP.MaxMind; m.AccountID != "" {
				srvCfg.MaxMind = geoip.MaxMind{AccountID: m.AccountID, LicenseKey: m.LicenseKey, Edition: m.Edition, URL: m.URL}
			}
			if err := config.PrepareSocket(socketPath()); err != nil {
				return err
			}
			srv, err := server.New(cmd.Context(), srvCfg)
			if err != nil {
				return err
			}
			defer srv.Close()
			token, err := srv.OnboardingToken()
			if err != nil {
				return err
			}
			if token != "" {
				base := srvCfg.PublicURL
				if base == "" {
					base = "http://" + listen
					if strings.HasPrefix(listen, ":") {
						base = "http://localhost" + listen
					}
				}
				// The token rides in the fragment, which browsers do not send to servers or proxies.
				slog.Info("no accounts yet; open this link to create the first one", "url", strings.TrimSuffix(base, "/")+"/ui/onboarding#token="+token)
			}
			handler, err := srv.Handler()
			if err != nil {
				return err
			}
			socket, err := control.Listen(socketPath())
			if err != nil {
				return err
			}
			defer os.Remove(socketPath())
			go func() {
				if err := control.Serve(socket, srv.AdminServer()); err != nil {
					slog.Error("control socket stopped", "error", err)
				}
			}()
			// Plain HTTP/2 lets a TLS-terminating proxy multiplex the UI's long-lived streams.
			protocols := new(http.Protocols)
			protocols.SetHTTP1(true)
			protocols.SetUnencryptedHTTP2(true)
			httpServer := &http.Server{Addr: listen, Handler: handler, Protocols: protocols, ReadHeaderTimeout: 10 * time.Second}
			// Stop on a signal by returning, so the socket above is removed.
			ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
			defer stop()
			if whileStdin {
				go func() {
					_, _ = io.Copy(io.Discard, os.Stdin)
					stop()
				}()
			}
			go srv.KeepGeoIP(ctx)
			// The apps' Live Activities were forgotten with the last run: they are woken to give them again.
			srv.WakeApps()
			go func() {
				<-ctx.Done()
				httpServer.Close()
			}()
			if cfg.Push.Relay.Serve.Enable {
				relay, err := pushRelay(ctx, srv)
				if err != nil {
					return err
				}
				// Its own port, apart from the API: what it answers is for other servers, not people.
				relayServer := &http.Server{Addr: cfg.Push.Relay.Serve.Listen, Handler: relay, ReadHeaderTimeout: 10 * time.Second}
				go func() {
					<-ctx.Done()
					relayServer.Close()
				}()
				go func() {
					if err := relayServer.ListenAndServe(); err != nil && ctx.Err() == nil {
						slog.Error("push relay stopped", "error", err)
						stop()
					}
				}()
				slog.Info("push relay listening", "address", cfg.Push.Relay.Serve.Listen)
			}
			// Bound before it says so: Inaba.app signs in once it reads this line.
			ln, err := net.Listen("tcp", listen)
			if err != nil {
				return err
			}
			slog.Info("listening", "address", listen, "data", dataPath, "socket", socketPath())
			if err := httpServer.Serve(ln); err != nil && ctx.Err() == nil {
				return err
			}
			return nil
		},
	}
	// The defaults shown are loadSettings'; only flags actually given override the file and environment.
	f := cmd.Flags()
	f.String("listen", defaults.Listen, "address to serve on")
	logTo = ezmode.LogFileFlag(cmd)
	// Inaba.app holds the other end, so its server does not outlive it, however it ends.
	f.BoolVar(&whileStdin, "while-stdin", false, "stop once standard input closes")
	_ = f.MarkHidden("while-stdin")
	f.String("public-url", "", "URL browsers use to reach this server, such as https://inaba.example.com")
	f.StringSlice("ice-url", nil, "STUN URL for direct connections, such as stun:stun.example.com:3478; repeatable")
	f.Bool("stun-enable", false, "run the built-in STUN server and offer it to browsers and hosts; its UDP port must be reachable from outside")
	f.String("stun-listen", defaults.STUNListen, "UDP address of the built-in STUN server, with --stun-enable")
	f.String("oidc-issuer", "", "OIDC issuer URL; enables OIDC sign-in. Anyone the identity provider accepts gets an account, and shared hosts are open to every account unless made members-only, so limit who the provider lets in")
	f.String("oidc-client-id", "", "OIDC client id")
	f.String("oidc-client-secret", "", "OIDC client secret; prefer $INABA_OIDC__CLIENT_SECRET or a systemd credential, since others can see flags")
	f.String("oidc-name", defaults.OIDC.Name, "what the sign-in button calls the OIDC provider")
	f.StringSlice("oidc-scope", nil, "OIDC scope to ask for besides openid (default: profile, email); repeatable")
	f.StringToString("oidc-extra-param", nil, "extra parameter for the provider's sign-in URL, such as hd=example.com; repeatable")
	f.StringSlice("oidc-allowed-domain", nil, "email domain that may sign in through OIDC; repeatable")
	f.StringSlice("oidc-allowed-user", nil, "email address that may sign in through OIDC; repeatable")
	f.StringSlice("oidc-allowed-group", nil, "group whose members may sign in through OIDC; repeatable")
	f.String("oidc-groups-claim", "", "ID token claim listing the user's groups (default: groups)")
	f.Bool("oidc-email-verified-required", defaults.OIDC.EmailVerifiedRequired, "email rules match only addresses the provider marked verified")
	f.StringSlice("oidc-admin-group", nil, "group whose members are administrators; when set, the provider decides who is one; repeatable")
	f.StringSlice("trusted-proxy", nil, "reverse proxy, as a CIDR or address, whose X-Forwarded-For says who the client is; repeatable")
	f.StringSlice("frame-ancestor", nil, "page allowed to show the UI in a frame, as a CSP frame-ancestors source (default: 'self'); repeatable")
	f.Bool("notify-private", false, "let notification channels post to addresses inside this network (loopback, private, link-local)")
	f.Bool("push-relay", false, "send the apps' notifications to the push relay each device names, sealed and signed by this server")
	f.StringSlice("push-relay-allow", nil, "the only push relay devices may name, by URL; may be plain http or on this network, as one on the same LAN is; repeatable (default: any https relay outside this network)")
	f.Bool("push-relay-serve", false, "run a push relay here, with the apps' APNs key or FCM credentials")
	f.String("push-relay-listen", defaults.Push.Relay.Serve.Listen, "address of the push relay, with --push-relay-serve")
	f.String("push-apns-key", "", "the APNs .p8 key, or its file; prefer $INABA_PUSH__RELAY__SERVE__APNS__KEY or a systemd credential, since others can see flags")
	f.String("push-apns-key-id", "", "the APNs key's id")
	f.String("push-apns-team-id", "", "the team the APNs key is from")
	f.String("push-apns-topic", defaults.Push.Relay.Serve.APNs.Topic, "the iOS app's bundle id; the watch app's topic is it + \".watch\"")
	f.StringSlice("push-apns-voip-app", nil, "bundle id of an app of the key's team the relay may wake for calls (PushKit VoIP); repeatable")
	f.String("push-fcm-credentials", "", "the Firebase service account's JSON, or its file")
	return cmd
}
