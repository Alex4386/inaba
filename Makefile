BUF := go run github.com/bufbuild/buf/cmd/buf@v1.75.0

.PHONY: all gen gen-tools deps web build test notices libinaba libinaba-yoke libinaba-test app dmg install-app yoke kit-test
all: gen web build

OPENAPI = $(BUF) generate --template '{"version":"v2",$(MANAGED),"plugins":[{"local":["go","tool","protoc-gen-openapi"],"out":"gen/openapi","opt":["fq_schema_naming=false","naming=proto","title=inaba API","version=v1"],"strategy":"all"}]}'

# The code generators are built here, at the versions the code pins, so make gen asks buf.build for nothing but
# the googleapis protos the first time (buf.lock pins them; ~/.cache/buf keeps them): TypeScript's from
# tools/protoc-gen-es (pnpm; apart from the web app, whose newer protobuf runtime it cannot run on), Swift's from
# InabaKit's Package.resolved (swift build). Without pnpm or swift, as on CI's Linux runner, buf.build runs the
# same version instead; keep the versions named below equal to those.
ES_LOCAL = tools/protoc-gen-es/node_modules/.bin/protoc-gen-es
SWIFT_PLUGINS = apps/apple/InabaKit/.build/release
plugin = $(if $(wildcard $(1)),"local":"$(1)","remote":"$(2)")
# buf.gen.yaml's managed options, which the TypeScript carries in its descriptors as Go's do.
MANAGED = "managed":{"enabled":true,"disable":[{"file_option":"go_package","module":"buf.build/googleapis/googleapis"}],"override":[{"file_option":"go_package_prefix","value":"github.com/Alex4386/inaba/gen"}]}
TS_TEMPLATE = '{"version":"v2",$(MANAGED),"plugins":[{$(call plugin,$(ES_LOCAL),buf.build/bufbuild/es:v2.2.3),"out":"web/src/gen","opt":"target=ts","include_imports":true}]}'
# InabaProto holds every message once; InabaAPI the Connect clients over them.
SWIFT_TEMPLATE = '{"version":"v2","plugins":[{$(call plugin,$(SWIFT_PLUGINS)/protoc-gen-swift,buf.build/apple/swift:v1.31.0),"out":"apps/apple/InabaKit/Sources/InabaProto/Generated","opt":"Visibility=Public"},{$(call plugin,$(SWIFT_PLUGINS)/protoc-gen-connect-swift,buf.build/connectrpc/swift:v1.2.3),"out":"apps/apple/InabaKit/Sources/InabaAPI/Generated","opt":["Visibility=Public","ExtraModuleImports=InabaProto","GenerateAsyncMethods=true","GenerateCallbackMethods=false"]}]}'

# A generator that cannot be built here is left to buf.build, rather than failing make gen.
gen-tools:
	-if command -v pnpm >/dev/null; then cd tools/protoc-gen-es && pnpm install --frozen-lockfile --silent; fi
	-if command -v swift >/dev/null; then \
		swift build -c release --package-path apps/apple/InabaKit --product protoc-gen-swift && \
		swift build -c release --package-path apps/apple/InabaKit --product protoc-gen-connect-swift; fi

# The googleapis protos again, after a change to buf.yaml's deps: this one asks buf.build.
deps:
	$(BUF) dep update

gen: gen-tools
	$(BUF) generate
	# TypeScript, with google/api's own as the protos import them.
	$(BUF) generate --template $(TS_TEMPLATE)
	# One OpenAPI document for the whole REST API, with the hosts' operations moved to
	# where the server serves them: /v1/hosts/{host_id}/...
	$(OPENAPI)
	go run ./internal/tools/openapihost gen/openapi/openapi.yaml
	# Swift: cleared first, so a proto removed takes its file with it.
	rm -rf apps/apple/InabaKit/Sources/InabaProto/Generated apps/apple/InabaKit/Sources/InabaAPI/Generated
	$(BUF) generate --template $(SWIFT_TEMPLATE) --path proto/inaba

web:
	cd web && pnpm install && pnpm build

build:
	go build -o bin/ ./cmd/inaba ./cmd/inaba-server

# The host as a C library, for an app that carries it (see cmd/libinaba/libinaba.h). Only this
# needs cgo; the binaries above are built without it. MACOS_MIN is the app's minimum macOS too
# (make-app.sh gives it to Xcode; InabaKit's Package.swift platforms must say the same).
MACOS_MIN = 15.0
# MAC_ARCHS is what libinaba and Inaba.app are built for: both kinds of Mac, as released, each slice built on its
# own and joined with lipo. `make app MAC_ARCHS=arm64` builds only this Mac's, about twice as fast, to try a change.
MAC_ARCHS = arm64 x86_64
libinaba:
	mkdir -p build
	$(foreach a,$(MAC_ARCHS),CGO_ENABLED=1 GOARCH=$(subst x86_64,amd64,$(a)) CC="clang -arch $(a)" MACOSX_DEPLOYMENT_TARGET=$(MACOS_MIN) CGO_CFLAGS=-mmacosx-version-min=$(MACOS_MIN) CGO_LDFLAGS=-mmacosx-version-min=$(MACOS_MIN) \
		go build -buildmode=c-archive -ldflags="-X github.com/Alex4386/inaba/internal/version.version=$(VERSION)" -o build/$(a)/libinaba.a ./cmd/libinaba &&) \
	lipo -create $(MAC_ARCHS:%=build/%/libinaba.a) -output build/libinaba.a
	cp cmd/libinaba/libinaba.h cmd/libinaba/libinaba.yoke.h build/

# libinaba's yoke subset (cmd/libinaba/libinaba.yoke.h, built with -tags yoke), twice: for yoke itself, with its
# direct connections to hosts (-tags yoke,webrtc, which brings WebRTC), build/LibinabaYoke.xcframework; and for its
# notification extension without them, build/LibinabaYokeExtension.xcframework. Each is for iPhone and iPad, the
# Simulator, Mac Catalyst, and this Mac for InabaKit's tests. Mac Catalyst is arm64 and x86_64, as an archive for
# the Mac App Store is built for both; the rest arm64 only: yoke's targets leave the Simulator's x86_64 out.
# IOS_MIN is InabaYoke's deployment target, and Package.swift's iOS platform.
IOS_MIN = 18.0
# yoke_slice builds one: its folder, GOOS (Catalyst runs on macOS's kernel, so darwin), the SDK, clang's target,
# GOARCH (arm64 unless given), the build tags, and the folder slices go in.
yoke_slice = CGO_ENABLED=1 GOOS=$(2) GOARCH=$(or $(5),arm64) CC="$$(xcrun --sdk $(3) -f clang) -isysroot $$(xcrun --sdk $(3) --show-sdk-path) -target $(4)" \
	go build -tags $(6) -trimpath -buildmode=c-archive -o $(7)/$(1)/libinaba-yoke.a ./cmd/libinaba
# yoke_xcframework builds the slices with the tags given ($(1)) in their folder ($(2)) into the xcframework ($(3)).
define yoke_xcframework
	rm -rf $(2) $(3)
	$(call yoke_slice,ios,ios,iphoneos,arm64-apple-ios$(IOS_MIN),,$(1),$(2))
	$(call yoke_slice,simulator,ios,iphonesimulator,arm64-apple-ios$(IOS_MIN)-simulator,,$(1),$(2))
	$(call yoke_slice,catalyst-arm64,darwin,macosx,arm64-apple-ios$(IOS_MIN)-macabi,,$(1),$(2))
	$(call yoke_slice,catalyst-x86_64,darwin,macosx,x86_64-apple-ios$(IOS_MIN)-macabi,amd64,$(1),$(2))
	mkdir -p $(2)/catalyst
	lipo -create $(2)/catalyst-arm64/libinaba-yoke.a $(2)/catalyst-x86_64/libinaba-yoke.a -output $(2)/catalyst/libinaba-yoke.a
	$(call yoke_slice,macos,darwin,macosx,arm64-apple-macos$(MACOS_MIN),,$(1),$(2))
	mkdir -p $(2)/include
	cp cmd/libinaba/libinaba.yoke.h $(2)/include/
	xcodebuild -create-xcframework $(foreach s,ios simulator catalyst macos,-library $(2)/$(s)/libinaba-yoke.a -headers $(2)/include) -output $(3)
	touch $(3)
endef
# Remade only when what goes into it changed, so Xcode runs this before every build of yoke and its extension.
YOKE_SOURCES = $(shell find cmd internal gen pkg -type f ! -name '*_test.go') go.mod go.sum Makefile
YOKE_TAGS_WEBRTC = yoke,webrtc
libinaba-yoke: build/LibinabaYoke.xcframework build/LibinabaYokeExtension.xcframework
build/LibinabaYoke.xcframework: $(YOKE_SOURCES)
	$(call yoke_xcframework,$(YOKE_TAGS_WEBRTC),build/yoke,build/LibinabaYoke.xcframework)
build/LibinabaYokeExtension.xcframework: $(YOKE_SOURCES)
	$(call yoke_xcframework,yoke,build/yoke-extension,build/LibinabaYokeExtension.xcframework)

# Inaba.app, built and signed (apps/apple/InabaClient/make-app.sh), then put in /Applications in place of the one there.
# Quit the running one first: macOS keeps a running app's old binary until it is reopened.
app: libinaba
	MAC_ARCHS="$(MAC_ARCHS)" apps/apple/InabaClient/make-app.sh
# The Inaba.app make app built, in a disk image beside a link to Applications (apps/apple/InabaClient/dmg.py;
# pip install dmgbuild), as it is released. Signed as the app is; an app signed ad hoc leaves it unsigned.
dmg:
	rm -f build/inaba.dmg
	# The window's arrow, drawn from .github/files/dmg-background.svg at 1x and 2x into one Retina TIFF (sips reads SVG).
	sips -s format png .github/files/dmg-background.svg --out build/dmg-background.png >/dev/null
	sips -s format png -z 640 1080 .github/files/dmg-background.svg --out build/dmg-background@2x.png >/dev/null
	tiffutil -cathidpicheck build/dmg-background.png build/dmg-background@2x.png -out build/dmg-background.tiff
	dmgbuild -s apps/apple/InabaClient/dmg.py -D app=build/Inaba.app -D background=build/dmg-background.tiff Inaba build/inaba.dmg
	id=$$(codesign -dvv build/Inaba.app 2>&1 | sed -n 's/^Authority=//p' | head -1); \
	if [ -n "$$id" ]; then codesign --timestamp --sign "$$id" build/inaba.dmg; fi
install-app: app
	rm -rf /Applications/Inaba.app /Applications/inaba.app
	ditto build/Inaba.app /Applications/Inaba.app

# yoke (apps/apple, target InabaYoke), the iPhone and iPad app, built for the Simulator unsigned: a check that it
# compiles. Run and sign it, and Inaba.app (InabaClient), from Xcode: open apps/apple/Inaba.xcodeproj.
yoke: libinaba-yoke
	xcodebuild -project apps/apple/Inaba.xcodeproj -scheme InabaYoke -destination 'generic/platform=iOS Simulator' \
		-derivedDataPath build/xcode CODE_SIGNING_ALLOWED=NO -quiet build

# InabaKit's tests; INABA_TEST_SERVER, INABA_TEST_USER and INABA_TEST_PASSWORD add one against a throwaway server.
kit-test: libinaba-yoke
	swift test --package-path apps/apple/InabaKit

# Starts and stops the library's host from a C program, with a desktop that answers.
LIBINABA_LDFLAGS = $(if $(filter Darwin,$(shell uname)),-framework CoreFoundation -framework Security -framework IOKit -lresolv,-lpthread)
libinaba-test: libinaba
	$(CC) -o build/libinaba-smoke cmd/libinaba/testdata/smoke.c -Ibuild build/libinaba.a $(LIBINABA_LDFLAGS)
	build/libinaba-smoke

# The licenses of what the binaries carry; run it after changing dependencies.
notices:
	node scripts/notices.mjs

test:
	go test ./...
