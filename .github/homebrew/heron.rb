# Template for themarinafoundry/homebrew-tap/Formula/heron.rb.
# The release workflow fills in @URL@ and @SHA256@ from the tag.
class Heron < Formula
  desc "Sync your apps and their settings across Macs"
  homepage "https://github.com/themarinafoundry/heron"
  url "@URL@"
  sha256 "@SHA256@"
  license "MIT"
  head "https://github.com/themarinafoundry/heron.git", branch: "main"

  depends_on "go" => :build
  depends_on :macos

  def install
    system "go", "build", *std_go_args(ldflags: "-s -w -X main.version=#{version}"), "./cmd/heron"
  end

  test do
    assert_match version.to_s, shell_output("#{bin}/heron --version")
  end
end
