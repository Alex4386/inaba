#!/usr/bin/env node
// Writes THIRD_PARTY_NOTICES.txt: the licenses of everything inaba's binaries and apps carry. Run it
// with `make notices` after changing dependencies; it needs web/node_modules installed, a JDK
// (for Gradle), and the network (the Swift packages' licenses and libvterm's are read from GitHub).
//
// Go modules are those linked into either binary on any system released. Web packages are
// those the bundle's source maps name, and the ones that ship only styles or fonts. The apps'
// sections list what each links: the Android app's release classpath of both flavours, the Swift
// packages the Apple apps resolve, and the Go modules in libinaba as each app builds it.
import { execFileSync } from "node:child_process";
import fs from "node:fs";
import os from "node:os";
import path from "node:path";
import { fileURLToPath } from "node:url";

const root = path.resolve(path.dirname(fileURLToPath(import.meta.url)), "..");
const web = path.join(root, "web");
const isNotice = /^(un)?licen[sc]e|^copying|^notice|^third-?party-?notices|\.license\.txt$/i;

// What source maps do not show: stylesheets and fonts.
const styles = ["pretendard", "@fontsource-variable/geist", "@fontsource-variable/jetbrains-mono", "tailwindcss", "tw-animate-css", "@tailwindcss/typography", "shadcn"];

// Code and pictures kept in this repository, and what a license asks to be said.
const copied = [
  { name: "shadcn/ui (components in web/src/components/ui)", license: "MIT", url: "https://github.com/shadcn-ui/ui", text: "Copyright (c) 2023 shadcn", mit: true },
  { name: "ReUI (components in web/src/components/reui)", license: "MIT", url: "https://github.com/keenthemes/reui", text: "Copyright (c) 2025 Keenthemes Inc", mit: true },
  { name: "Simple Icons (system marks in web/src/components/host-icon.tsx and Inaba Yoke for Android's ui/WorkspaceScreen.kt)", license: "CC0-1.0", url: "https://github.com/simple-icons/simple-icons", text: "Dedicated to the public domain under CC0 1.0. The marks remain trademarks of their owners." },
  { name: "Google APIs (generated code from google/api/*.proto)", license: "Apache-2.0", url: "https://github.com/googleapis/googleapis", text: "Copyright Google LLC. The Apache License 2.0 is reproduced below." },
];
const remarks = {
  elkjs: "Dual-licensed EPL-2.0 OR GPL-3.0-or-later; inaba uses it under EPL-2.0. Its source: https://github.com/kieler/elkjs and https://github.com/eclipse-elk/elk",
  dompurify: "Dual-licensed MPL-2.0 OR Apache-2.0; inaba uses it under Apache-2.0.",
  "github.com/hashicorp/yamux": "MPL-2.0, used unmodified. Its source: https://github.com/hashicorp/yamux",
  "simonbs/TreeSitterLanguages": "It carries tree-sitter's grammars for each language, each its authors' under its own license, which it does not reproduce.",
};

const read = (f) => fs.readFileSync(f, "utf8").replace(/\r\n/g, "\n").replace(/[ \t]+$/gm, "").trim();
function noticesIn(dir) {
  return fs.readdirSync(dir, { withFileTypes: true })
    .filter((e) => e.isFile() && isNotice.test(e.name) && !/\.(go|js|ts|json)$/.test(e.name))
    .map((e) => e.name).sort()
    .map((n) => read(path.join(dir, n))).filter(Boolean);
}

// The binaries by default; libinaba, with cgo and the tags an app builds it with, for the apps.
const binaries = [["linux", "amd64"], ["linux", "arm64"], ["darwin", "arm64"], ["windows", "amd64"], ["windows", "arm64"]].map(([GOOS, GOARCH]) => ({ GOOS, GOARCH, CGO_ENABLED: "0" }));
function goModules(builds = binaries, pkgs = ["./cmd/inaba", "./cmd/inaba-server"]) {
  const found = new Map();
  for (const { tags, ...env } of builds) {
    const out = execFileSync("go", ["list", "-deps", ...(tags ? ["-tags", tags] : []), "-f", "{{with .Module}}{{.Path}}|{{.Version}}|{{.Dir}}{{end}}|{{.Dir}}", ...pkgs], {
      cwd: root, encoding: "utf8", maxBuffer: 1 << 26, env: { ...process.env, ...env },
    });
    for (const line of out.split("\n")) {
      const [name, version, dir, pkg] = line.split("|");
      if (!pkg || name === "github.com/Alex4386/inaba") continue;
      const m = found.get(name) ?? { name, version, dir, texts: new Set() };
      found.set(name, m);
      // A package may carry a license of its own below the module's.
      for (let d = pkg; d.startsWith(dir); d = path.dirname(d)) {
        for (const t of noticesIn(d)) m.texts.add(t);
        if (d === dir) break;
      }
    }
  }
  const goroot = execFileSync("go", ["env", "GOROOT"], { cwd: root, encoding: "utf8" }).trim();
  const version = execFileSync("go", ["env", "GOVERSION"], { cwd: root, encoding: "utf8" }).trim();
  // Homebrew keeps Go's LICENSE beside GOROOT (libexec) rather than in it.
  const goLicense = [path.join(goroot, "LICENSE"), path.join(goroot, "..", "LICENSE")].find((f) => fs.existsSync(f));
  found.set("", { name: "The Go standard library and runtime", version, texts: new Set([read(goLicense ?? path.join(goroot, "LICENSE"))]) });
  return [...found.values()].map((m) => ({ ...m, url: m.dir ? `https://pkg.go.dev/${m.name}` : "https://go.dev" }));
}

function webPackages() {
  const out = fs.mkdtempSync(path.join(os.tmpdir(), "inaba-notices-"));
  const dirs = new Set();
  try {
    execFileSync(path.join(web, "node_modules/.bin/vite"), ["build", "--outDir", out, "--emptyOutDir", "--sourcemap", "--logLevel", "error"], { cwd: web, stdio: ["ignore", "ignore", "inherit"] });
    for (const f of fs.readdirSync(out, { recursive: true })) {
      if (!String(f).endsWith(".map")) continue;
      for (const s of JSON.parse(fs.readFileSync(path.join(out, String(f)), "utf8")).sources) {
        const m = s.match(/node_modules\/\.pnpm\/.*node_modules\/((?:@[^/]+\/)?[^/]+)/);
        if (m) dirs.add(path.join(web, m[0]));
      }
    }
  } finally {
    fs.rmSync(out, { recursive: true, force: true });
  }
  for (const s of styles) dirs.add(fs.realpathSync(path.join(web, "node_modules", s)));
  const found = new Map();
  for (const dir of dirs) {
    const p = JSON.parse(fs.readFileSync(path.join(dir, "package.json"), "utf8"));
    const key = `${p.name}@${p.version}`;
    const author = typeof p.author === "string" ? p.author : p.author?.name;
    const repo = typeof p.repository === "string" ? p.repository : p.repository?.url;
    found.set(key, { name: p.name, version: p.version, license: p.license, dir, author, url: `https://www.npmjs.com/package/${p.name}`, repo, texts: new Set(noticesIn(dir)) });
  }
  return [...found.values()];
}

// Inaba Yoke for Android: what Gradle resolves for a release of each flavour, each with its POM (and the
// POMs it inherits from), which name its license. The play flavour adds Google's push on top of fdroid's.
const gradleTask = `allprojects {
  if (path != ":app") return
  tasks.register("inabaNotices") {
    notCompatibleWithConfigurationCache("reads configurations as it runs")
    doLast {
      def pom = { String g, String n, String v -> project.configurations.detachedConfiguration(project.dependencies.create("$g:$n:$v@pom")).singleFile }
      ["fdroid", "play"].each { f ->
        project.configurations["\${f}ReleaseRuntimeClasspath"].incoming.resolutionResult.allComponents.each { c ->
          if (!(c.id instanceof ModuleComponentIdentifier)) return
          def id = c.id, file = pom(id.group, id.module, id.version)
          println "inaba-notices|$f|$id.group:$id.module:$id.version|$file"
          for (def p = new groovy.xml.XmlSlurper().parse(file).parent; p.size() > 0; ) {
            def pf = pom(p.groupId.text(), p.artifactId.text(), p.version.text())
            println "inaba-notices|parent|\${p.groupId.text()}:\${p.artifactId.text()}:\${p.version.text()}|$pf"
            p = new groovy.xml.XmlSlurper().parse(pf).parent
          }
        }
      }
    }
  }
}
`;
function androidLibraries() {
  const dir = fs.mkdtempSync(path.join(os.tmpdir(), "inaba-notices-"));
  let out;
  try {
    fs.writeFileSync(path.join(dir, "notices.gradle"), gradleTask);
    out = execFileSync(path.join(root, "apps/android/gradlew"), ["-q", "--init-script", path.join(dir, "notices.gradle"), ":app:inabaNotices"], {
      cwd: path.join(root, "apps/android"), encoding: "utf8", maxBuffer: 1 << 26, stdio: ["ignore", "pipe", "inherit"],
    });
  } catch (e) {
    throw new Error(`Inaba Yoke for Android: Gradle could not list its libraries (${e.message.split("\n")[0]}). It needs a JDK, and the network for what Gradle has not downloaded yet.`);
  } finally {
    fs.rmSync(dir, { recursive: true, force: true });
  }
  const poms = new Map(), flavours = new Map();
  for (const line of out.split("\n")) {
    const [tag, flavour, id, file] = line.split("|");
    if (tag !== "inaba-notices") continue;
    poms.set(id, read(file));
    if (flavour !== "parent") flavours.set(id, [...(flavours.get(id) ?? []), flavour]);
  }
  if (!flavours.size) throw new Error("Inaba Yoke for Android: Gradle listed no libraries");
  const tag = (x, t) => [...(x ?? "").matchAll(new RegExp(`<${t}>([\\s\\S]*?)</${t}>`, "g"))].map((m) => m[1].trim());
  // What a POM leaves out, its parent says.
  const field = (id, get) => {
    const x = poms.get(id);
    const v = get(x);
    if (v) return v;
    const p = tag(x, "parent")[0];
    return p ? field(`${tag(p, "groupId")[0]}:${tag(p, "artifactId")[0]}:${tag(p, "version")[0]}`, get) : undefined;
  };
  const found = [];
  for (const [id, fl] of flavours) {
    // A BOM or a parent: no code of its own.
    if (/<packaging>pom<\/packaging>/.test(poms.get(id))) continue;
    const [group, name, version] = id.split(":");
    const license = field(id, (x) => tag(tag(x, "licenses")[0], "license")[0]);
    if (!license) throw new Error(`${id}: its POM names no license; add it by hand`);
    const lname = tag(license, "name")[0], lurl = tag(license, "url")[0];
    const author = field(id, (x) => tag(tag(x, "organization")[0], "name")[0] ?? tag(tag(x, "developers")[0], "name").join(", ")) || undefined;
    found.push({
      name: `${group}:${name}`, version, author, license: /apache/i.test(lname) ? "Apache-2.0" : lname, licenseUrl: lurl,
      url: `https://mvnrepository.com/artifact/${group}/${name}/${version}`, texts: new Set(), note: fl.includes("fdroid") ? undefined : "In the play flavour only.",
    });
  }
  return found;
}

// The Swift packages Inaba.xcodeproj (Inaba Client and Inaba Yoke) and InabaKit resolve.
const swiftResolved = ["apps/apple/Inaba.xcodeproj/project.xcworkspace/xcshareddata/swiftpm/Package.resolved", "apps/apple/InabaKit/Package.resolved"];
// shortcut: Xcode keeps the packages' checkouts on a Mac only, so their license files are read from GitHub at the
// revision resolved, which needs the network (and GITHUB_TOKEN, if GitHub's 60 calls an hour for no token run out).
async function github(url, raw) {
  const headers = process.env.GITHUB_TOKEN ? { authorization: `Bearer ${process.env.GITHUB_TOKEN}` } : {};
  let res;
  try {
    res = await fetch(url, { headers });
  } catch (e) {
    throw new Error(`could not fetch ${url} (${e.cause?.code ?? e.message}): the Apple apps' and Android's native licenses are read from GitHub, which needs the network`);
  }
  if (!res.ok) throw new Error(`${url}: ${res.status} ${res.statusText}${res.status === 403 || res.status === 429 ? " (set GITHUB_TOKEN)" : ""}`);
  return raw ? (await res.text()).replace(/\r\n/g, "\n").replace(/[ \t]+$/gm, "").trim() : res.json();
}
async function swiftPackages() {
  const pins = new Map();
  for (const f of swiftResolved) for (const p of JSON.parse(fs.readFileSync(path.join(root, f), "utf8")).pins) pins.set(p.identity, p);
  return Promise.all([...pins.values()].map(async (p) => {
    const repo = p.location.match(/github\.com\/(.+?)(\.git)?$/)?.[1];
    if (!repo) throw new Error(`${p.identity}: not on GitHub (${p.location}); add its license by hand`);
    const rev = p.state.revision;
    const [license, tree] = await Promise.all([github(`https://api.github.com/repos/${repo}/license?ref=${rev}`), github(`https://api.github.com/repos/${repo}/git/trees/${rev}?recursive=1`)]);
    // Its own license and those of what it carries inside (HighlightSwift's highlight.js, swift-nio's llhttp).
    const files = tree.tree.filter((e) => e.type === "blob" && isNotice.test(path.basename(e.path)) && !/^(Tests?|\.github)\//.test(e.path)).map((e) => e.path).sort();
    const texts = await Promise.all(files.map((f) => github(`https://raw.githubusercontent.com/${repo}/${rev}/${f}`, true)));
    return { name: repo, version: p.state.version ?? rev.slice(0, 12), license: license.license?.spdx_id, url: p.location.replace(/\.git$/, ""), texts: new Set(texts.filter(Boolean)) };
  }));
}

const mit = read(path.join(root, "LICENSE")).split("\n").slice(4).join("\n");
const byName = (a, b) => (a.name < b.name ? -1 : a.name > b.name ? 1 : 0);
const go = goModules().sort(byName);
const npm = webPackages().sort(byName);

// The Apache License, as one of the modules has it.
const apache = [...go.find((m) => m.name === "github.com/spf13/cobra").texts][0];
const missing = [];
// Part of it is Google's, under a BSD license its files carry at their top.
const protobuf = npm.find((p) => p.name === "@bufbuild/protobuf");
let protobufBsd;
if (protobuf) {
  const head = read(path.join(protobuf.dir, "dist/esm/wire/varint.js")).match(/^\/\/ Copyright 2008[\s\S]*?(?=\n[^/])/m);
  if (!head) throw new Error("@bufbuild/protobuf: its BSD notice is not where it was");
  protobufBsd = head[0].replace(/^\/\/ ?/gm, "").trim();
  protobuf.texts.add(apache).add(protobufBsd);
}

// Pretendard's license is copied into the comment at the head of its stylesheets.
const pretendard = npm.find((p) => p.name === "pretendard");
if (pretendard) {
  const head = read(path.join(pretendard.dir, "dist/web/variable/pretendardvariable-dynamic-subset.css")).match(/^\/\*([\s\S]*?)\*\//);
  // The comment points to the license "copied below"; the OFL's own text, from Geist's, follows it.
  const geist = npm.find((p) => p.name === "@fontsource-variable/geist");
  const ofl = [...(geist?.texts ?? [])].map((t) => t.match(/-+\nSIL OPEN FONT LICENSE Version[\s\S]*/)?.[0]).find(Boolean);
  if (!head || !ofl) throw new Error("pretendard: its license is not where it was");
  pretendard.texts.add(`${head[1].trim()}\n\n${ofl.trim()}`);
}

// A POM names a license and carries no text of it: the standard one, as for a web package without a file.
const android = androidLibraries().sort(byName);
for (const m of android) {
  if (m.license === "Apache-2.0") m.texts.add(apache);
  else if (m.license === "MIT") m.texts.add(`Copyright (c) ${m.author ?? `the authors of ${m.name}`}\n\n${mit}`);
  // Protocol Buffers' (and datastore's copy of it), the same notice @bufbuild/protobuf keeps.
  else if (m.license === "BSD-3-Clause" && /protobuf/.test(m.name) && protobufBsd) m.texts.add(protobufBsd);
  // Google's own terms for Play services and Firebase, which ask for no notice in the app. What they carry of
  // others' is in each one's third_party_licenses.txt.
  else if (m.license === "Android Software Development Kit License") m.texts.add(`${m.license}: ${m.licenseUrl}`);
  else throw new Error(`${m.name}: no license text for ${m.license}; add it by hand`);
}
// Native code inside an AAR that its POM does not name: termlib's terminal is libvterm, built from its own copy.
const termlib = android.find((m) => m.name === "org.connectbot:termlib");
if (!termlib) throw new Error("org.connectbot:termlib is not in the Android app any more: drop libvterm from the notices");
const vterm = await github(`https://raw.githubusercontent.com/connectbot/termlib/${termlib.version}/lib/src/main/cpp/libvterm/LICENSE`, true);
android.push({ name: "libvterm (native, in org.connectbot:termlib)", license: "MIT", url: "https://www.leonerd.org.uk/code/libvterm/", texts: new Set([vterm]) });
// libinaba as each app builds it: Gradle's ABIs; yoke's slices (its notification extension's, without webrtc, are
// fewer) and Inaba Client's full libinaba for the Mac.
const libinaba = (builds) => goModules(builds.map(([GOOS, GOARCH, tags]) => ({ GOOS, GOARCH, tags, CGO_ENABLED: "1" })), ["./cmd/libinaba"]).sort(byName);
const androidGo = libinaba(["arm64", "arm", "amd64", "386"].map((a) => ["android", a, "yoke,webrtc"]));
const appleGo = libinaba([["ios", "arm64", "yoke,webrtc"], ["darwin", "arm64", "yoke,webrtc"], ["darwin", "amd64", "yoke,webrtc"], ["darwin", "arm64"], ["darwin", "amd64"]]);
const swift = (await swiftPackages()).sort(byName);

// Each text once, under the names it covers.
const texts = new Map();
const entry = (m) => {
  const lines = [`${m.name}${m.version ? ` ${m.version}` : ""}${m.license ? ` (${m.license})` : ""}`, `  ${m.url}`];
  if (remarks[m.name]) lines.push(`  ${remarks[m.name]}`);
  if (m.note) lines.push(`  ${m.note}`);
  if (m.texts.size === 0) {
    // No file of its own: what its package.json says has to do.
    const who = `Copyright (c) ${m.author ?? `the authors of ${m.name}`}`;
    if (/^\(?MIT/.test(m.license ?? "")) m.texts.add(`${who}\n\n${mit}`);
    else if (/^\(?Apache-2\.0/i.test(m.license ?? "")) m.texts.add(apache);
    // These ask for no notice to be kept.
    else if (m.license === "Unlicense" || m.license === "0BSD") m.texts.add(`${m.license}: https://spdx.org/licenses/${m.license}.html`);
    else throw new Error(`${m.name}: no license text found (${m.license}); add it by hand`);
    missing.push(`${m.name} (${m.license})`);
  }
  for (const t of m.texts) texts.set(t, [...(texts.get(t) ?? []), m.name]);
  return lines.join("\n");
};
const list = (title, items) => `${title}\n${"-".repeat(title.length)}\n\n${items.join("\n")}\n`;
const doc = [
  "inaba is under the MIT license (see LICENSE). It carries the work of others, listed here,\neach under its own license. The license texts follow the lists.\n",
  list("Go modules", go.map(entry)),
  list("Web packages", npm.map(entry)),
  list("Inaba Yoke for Android", android.map(entry)),
  list("Go modules in Inaba Yoke for Android (libinaba.so)", androidGo.map(entry)),
  list("Swift packages in Inaba Yoke and Inaba Client (Apple platforms)", swift.map(entry)),
  list("Go modules in Inaba Yoke and Inaba Client (libinaba, Apple platforms)", appleGo.map(entry)),
  list("In this repository", copied.map((c) => `${c.name} (${c.license})\n  ${c.url}${c.text ? `\n  ${c.text}` : ""}`)),
  "=".repeat(78) + "\nLicense texts\n" + "=".repeat(78) + "\n",
  `For: shadcn/ui, ReUI\n\n${mit}\n`,
];
for (const [text, names] of texts) doc.push(`${"-".repeat(78)}\nFor: ${[...new Set(names)].join(", ")}\n\n${text}\n`);
if (![...texts.keys()].some((t) => /Apache License\s+Version 2\.0/.test(t))) throw new Error("the Apache License is missing");
fs.writeFileSync(path.join(root, "THIRD_PARTY_NOTICES.txt"), doc.join("\n"));
if (missing.length) console.log(`no file of their own, so the standard text: ${missing.join(", ")}`);
console.log(`${go.length} Go modules, ${npm.length} web packages, ${android.length} Android libraries, ${swift.length} Swift packages, ${texts.size} texts`);
