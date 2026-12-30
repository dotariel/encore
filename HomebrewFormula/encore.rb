# Builds encore from a tagged release of its private repository. Homebrew clones the tag over SSH with
# your SSH key for github.com, so no token is needed. The release workflow
# rewrites the tag and revision below.
class Encore < Formula
  desc "Terminal music player your coding agent can DJ through MCP"
  homepage "https://github.com/dotariel/encore"
  license "MIT"
  url "git@github.com:dotariel/encore.git",
      using:    :git,
      tag:      "v0.10.1",
      revision: "03eef257cce588b8abeefe5bbf8b8778390e8daa"
  head "git@github.com:dotariel/encore.git", branch: "master", using: :git

  depends_on "go" => :build
  depends_on "ffmpeg"
  depends_on "yt-dlp"

  on_linux do
    depends_on "alsa-lib"
  end

  def install
    ENV["CGO_ENABLED"] = "0"
    cd "app" do
      system "go", "build", *std_go_args(ldflags: "-s -w -X encore/internal/cli.version=v#{version}"), "./cmd/encore"
    end
  end

  test do
    assert_match "encore v#{version}", shell_output("#{bin}/encore version")
  end
end
