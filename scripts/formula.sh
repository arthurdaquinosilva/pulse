#!/bin/sh
# formula.sh VERSION: print the Homebrew formula for release VERSION
# (v1.2.3), from dist/SHA256SUMS and this checkout's man page. Run it with
# the release's tag checked out, after `make dist`.
set -eu
v=$1
case $v in
	v[0-9]*-*|*[!v0-9.]*) echo "formula.sh: $v is not a release: check out its tag" >&2; exit 1 ;;
	v[0-9]*) ;;
	*) echo "formula.sh: $v is not a release: check out its tag" >&2; exit 1 ;;
esac
repo=https://github.com/arthurdaquinosilva/pulse
sum() {
	s=$(awk -v f="pulse-$1" '$2 == f { print $1 }' dist/SHA256SUMS)
	[ -n "$s" ] || { echo "formula.sh: no checksum for $1 in dist/SHA256SUMS" >&2; exit 1; }
	echo "$s"
}
da=$(sum darwin-arm64) di=$(sum darwin-amd64) la=$(sum linux-arm64) li=$(sum linux-amd64)
man=$(shasum -a 256 docs/pulse.1 | cut -d' ' -f1)
cat <<END
# pulse: a system monitor for macOS and Linux that explains what it shows.
# $repo
class Pulse < Formula
  desc "System monitor for the terminal that explains what it shows"
  homepage "$repo"
  license "MIT"

  on_macos do
    depends_on macos: :ventura

    on_arm do
      url "$repo/releases/download/$v/pulse-darwin-arm64"
      sha256 "$da"
    end
    on_intel do
      url "$repo/releases/download/$v/pulse-darwin-amd64"
      sha256 "$di"
    end
  end

  on_linux do
    on_arm do
      url "$repo/releases/download/$v/pulse-linux-arm64"
      sha256 "$la"
    end
    on_intel do
      url "$repo/releases/download/$v/pulse-linux-amd64"
      sha256 "$li"
    end
  end

  resource "man" do
    url "https://raw.githubusercontent.com/arthurdaquinosilva/pulse/$v/docs/pulse.1"
    sha256 "$man"
  end

  def install
    bin.install Dir["pulse-*"].first => "pulse"
    chmod 0755, bin/"pulse"
    generate_completions_from_executable(bin/"pulse", "completion")
    resource("man").stage { man1.install "pulse.1" }
  end

  test do
    assert_match "pulse v#{version}", shell_output("#{bin}/pulse --version")
    assert_match "complete", shell_output("#{bin}/pulse completion bash")
  end
end
END
