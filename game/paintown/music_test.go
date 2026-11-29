package paintown

import (
	"bytes"
	"encoding/binary"
	"io"
	"math"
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
	for _, path := range []string{"music/track.mod", "track.S3M", "track.XM", "track.It", "track.MP3", "track.OgG"} {
		if !supportedMusic(path) {
			t.Errorf("music search excluded %q", path)
		}
	}
	if supportedMusic("track.wav") {
		t.Error("music search included an unsupported format")
	}
}

func TestDecodeTrackerRejectsTruncatedFiles(t *testing.T) {
	for _, ext := range []string{".mod", ".s3m", ".xm", ".it", ".wav"} {
		if _, err := decodeTracker(ext, strings.NewReader("not a module"), 44100); err == nil {
			t.Errorf("accepted invalid %s music", ext)
		}
	}
}

func TestCompressedMusic(t *testing.T) {
	for _, ext := range []string{".mp3", ".ogg"} {
		t.Run(ext, func(t *testing.T) {
			if _, err := decodeCompressedMusic(ext, strings.NewReader("not audio"), 44100); err == nil {
				t.Fatal("accepted invalid compressed audio")
			}
			// Fixtures: 0.25 seconds of a generated 440 Hz mono tone at 22050 Hz.
			file, err := os.Open("testdata/music-tone" + ext)
			if err != nil {
				t.Fatal(err)
			}
			defer file.Close()
			const rate = 44100
			stream, err := decodeCompressedMusic(ext, file, rate)
			if err != nil {
				t.Fatal(err)
			}
			pcm := make([]byte, rate*8) // Long enough to cross several loop boundaries.
			if _, err := io.ReadFull(stream, pcm); err != nil {
				t.Fatalf("reading across loop boundaries: %v", err)
			}
			crossings := 0
			var prev float32
			for frame := rate / 10; frame < rate/5; frame++ {
				left := binary.LittleEndian.Uint32(pcm[frame*8:])
				right := binary.LittleEndian.Uint32(pcm[frame*8+4:])
				if left != right {
					t.Fatal("mono tone was not duplicated into both channels")
				}
				sample := math.Float32frombits(left)
				if prev < 0 && sample >= 0 {
					crossings++
				}
				prev = sample
			}
			if crossings < 42 || crossings > 45 {
				t.Fatalf("expected about 44 tone cycles in 0.1 seconds, got %d", crossings)
			}
		})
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
			stream, err := decodeTracker(musicExtension(path), file, 44100)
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
