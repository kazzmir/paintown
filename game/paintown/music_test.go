package paintown

import (
	"bytes"
	"io"
	"os"
	"strings"
	"testing"

	"github.com/kazzmir/paintown/game/data"
)

func TestLoopingMusic(t *testing.T) {
	restart := func() io.Reader { return strings.NewReader("abc") }
	music := &loopingMusic{stream: restart(), restart: restart}
	output := make([]byte, 8)
	if _, err := io.ReadFull(music, output); err != nil || string(output) != "abcabcab" {
		t.Fatalf("looping read: %q, %v", output, err)
	}
}

func TestSupportedMusic(t *testing.T) {
	for _, path := range []string{"music/track.mod", "track.S3M", "track.XM", "track.It"} {
		if !supportedMusic(path) {
			t.Errorf("music search excluded %q", path)
		}
	}
	if supportedMusic("track.ogg") {
		t.Error("music search included an unsupported format")
	}
}

func TestDecodeTrackerRejectsTruncatedFiles(t *testing.T) {
	for _, ext := range []string{".mod", ".s3m", ".xm", ".it", ".ogg"} {
		if _, err := decodeTracker(ext, strings.NewReader("not a module"), 44100); err == nil {
			t.Errorf("accepted invalid %s music", ext)
		}
	}
}

func TestTrackerSoundtrackAssets(t *testing.T) {
	t.Chdir("../..")
	for _, path := range []string{"music/aqua.s3m", "music/kilimanz.mod", "music/c_heaven.xm", "music/SM_TechTown.it"} {
		t.Run(path, func(t *testing.T) {
			file, err := data.LoadFile(path)
			if os.IsNotExist(err) {
				t.Skip("soundtrack asset not installed")
			}
			if err != nil {
				t.Fatal(err)
			}
			stream, err := decodeTracker(trackerExtension(path), file, 44100)
			file.Close() // Playback must not depend on the module file staying open.
			if err != nil {
				t.Fatal(err)
			}
			pcm := make([]byte, 44100*8) // One second of stereo float32 frames.
			if _, err := io.ReadFull(stream, pcm); err != nil {
				t.Fatal(err)
			}
			if bytes.Count(pcm, []byte{0}) == len(pcm) {
				t.Fatal("tracker rendered silence")
			}
		})
	}
}
