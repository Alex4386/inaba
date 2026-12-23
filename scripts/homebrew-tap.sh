#!/bin/sh
# Writes the Homebrew tap's formulae and cask for a release, from its SHA256SUMS:
#
#   scripts/homebrew-tap.sh v1.2.3 path/to/SHA256SUMS path/to/homebrew-tap
#
# Formula/inaba.rb is the host (and on Linux its desktop helper), Formula/inaba-server.rb the
# server, both from the same archives; Casks/inaba-app.rb is Inaba.app from its disk image.
# The release workflow runs it on each tag and pushes the result to Alex4386/homebrew-tap.
set -eu

tag=$1
sums=$2
tap=$3
version=${tag#v}
repo=https://github.com/Alex4386/inaba
base=$repo/releases/download/$tag

# The SHA-256 of a release file, from SHA256SUMS; the script stops when one is missing.
sum() {
  s=$(awk -v f="$1" '$2 == f || $2 == "*" f { print $1 }' "$sums")
  [ -n "$s" ] || { echo "no $1 in $sums" >&2; exit 1; }
  echo "$s"
}

# The on_macos and on_linux blocks of a formula, each architecture's archive.
platforms() {
  for os in macos linux; do
    goos=darwin
    [ "$os" = linux ] && goos=linux
    printf '  on_%s do\n' "$os"
    for arch in arm intel; do
      goarch=arm64
      [ "$arch" = intel ] && goarch=amd64
      file=inaba_${tag}_${goos}_${goarch}.tar.gz
      printf '    on_%s do\n      url "%s/%s"\n      sha256 "%s"\n    end\n' "$arch" "$base" "$file" "$(sum "$file")"
    done
    printf '  end\n'
  done
}

mkdir -p "$tap/Formula" "$tap/Casks"

cat > "$tap/Formula/inaba.rb" <<EOF
# Written by scripts/homebrew-tap.sh in Alex4386/inaba; changes here are replaced by the next release.
class Inaba < Formula
  desc "Host for inaba: runs coding agents on this machine for an inaba server"
  homepage "$repo"
  license "MIT"

  # Every release is followed, pre-releases too, which GitHub's latest leaves out.
  livecheck do
    url :stable
    regex(/^v?(\\d+(?:\\.\\d+)+(?:-[\\w.]+)?)\$/i)
    strategy :git
  end

$(platforms)

  def install
    bin.install "inaba"
    # The Linux desktop's input helper, which the host finds beside itself.
    bin.install "inaba-desktop-helper" if OS.linux?
  end

  def caveats
    <<~EOS
      Connect this host to your server and keep it running in the background:
        inaba ezmode install
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/inaba --version")
  end
end
EOF

cat > "$tap/Formula/inaba-server.rb" <<EOF
# Written by scripts/homebrew-tap.sh in Alex4386/inaba; changes here are replaced by the next release.
class InabaServer < Formula
  desc "Server for inaba: the web UI and API that hosts connect to"
  homepage "$repo"
  license "MIT"

  # Every release is followed, pre-releases too, which GitHub's latest leaves out.
  livecheck do
    url :stable
    regex(/^v?(\\d+(?:\\.\\d+)+(?:-[\\w.]+)?)\$/i)
    strategy :git
  end

$(platforms)

  def install
    bin.install "inaba-server"
  end

  def caveats
    <<~EOS
      Set it up and keep it running in the background:
        inaba-server ezmode install
    EOS
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/inaba-server --version")
  end
end
EOF

dmg=inaba-app_${tag}_darwin_universal.dmg
cat > "$tap/Casks/inaba-app.rb" <<EOF
# Written by scripts/homebrew-tap.sh in Alex4386/inaba; changes here are replaced by the next release.
cask "inaba-app" do
  version "$version"
  sha256 "$(sum "$dmg")"

  url "$repo/releases/download/v#{version}/inaba-app_v#{version}_darwin_universal.dmg"
  name "Inaba"
  desc "Menu bar app for an inaba host, with the inaba command inside"
  homepage "$repo"

  # Every release is followed, pre-releases too, which GitHub's latest leaves out.
  livecheck do
    url "$repo.git"
    regex(/^v?(\\d+(?:\\.\\d+)+(?:-[\\w.]+)?)\$/i)
    strategy :git
  end

  depends_on macos: :sequoia

  app "Inaba.app"
end
EOF
