package paintown

import (
	"bufio"
	"fmt"
	"io"
	"log"
	"math/rand/v2"
	"path/filepath"
	"strings"

	"github.com/hajimehoshi/ebiten/v2/audio"
	"github.com/hajimehoshi/ebiten/v2/audio/mp3"
	"github.com/hajimehoshi/ebiten/v2/audio/vorbis"
	"github.com/kazzmir/paintown/game/data"
	"github.com/kazzmir/tracker/it"
	"github.com/kazzmir/tracker/mod"
	"github.com/kazzmir/tracker/s3m"
	"github.com/kazzmir/tracker/xm"
)

func musicExtension(path string) string {
	return strings.ToLower(filepath.Ext(path))
}

func supportedMusic(path string) bool {
	switch musicExtension(path) {
	case ".mod", ".s3m", ".xm", ".it", ".mp3", ".ogg":
		return true
	default:
		return false
	}
}

// The tracker library renders one pass of little-endian stereo float32 PCM.
// Keep the parsed module in memory and make a fresh renderer on each repeat.
func decodeTracker(ext string, source io.ReadSeeker, rate int) (io.Reader, error) {
	var restart func() io.Reader
	switch ext {
	case ".mod":
		song, err := mod.Load(source)
		if err != nil {
			return nil, err
		}
		restart = func() io.Reader { return mod.MakePlayer(song, rate).RenderToPCM() }
	case ".s3m":
		song, err := s3m.Load(source)
		if err != nil {
			return nil, err
		}
		restart = func() io.Reader { return s3m.MakePlayer(song, rate).RenderToPCM() }
	case ".xm":
		song, err := xm.Load(source)
		if err != nil {
			return nil, err
		}
		restart = func() io.Reader { return xm.MakePlayer(song, rate).RenderToPCM() }
	case ".it":
		song, err := it.Load(source)
		if err != nil {
			return nil, err
		}
		restart = func() io.Reader { return it.MakePlayer(song, rate).RenderToPCM() }
	default:
		return nil, fmt.Errorf("unsupported music format %q", ext)
	}

	first := bufio.NewReader(restart())
	if _, err := first.Peek(8); err != nil { // One stereo float32 frame.
		return nil, fmt.Errorf("no audio in tracker module: %w", err)
	}
	return &loopingMusic{stream: first, restart: restart}, nil
}

type loopingMusic struct {
	stream  io.Reader
	restart func() io.Reader
}

func (music *loopingMusic) Read(dst []byte) (int, error) {
	if len(dst) == 0 {
		return 0, nil
	}
	n, err := music.stream.Read(dst)
	if err != io.EOF {
		return n, err
	}
	music.stream = music.restart()
	if n > 0 {
		return n, nil
	}
	return music.stream.Read(dst)
}

// decodeCompressedMusic streams stereo float32 PCM at the game's sample rate.
// The caller must keep source open for the lifetime of the player.
func decodeCompressedMusic(ext string, source io.ReadSeeker, rate int) (io.Reader, error) {
	var decoded interface {
		io.ReadSeeker
		Length() int64
		SampleRate() int
	}
	var err error
	switch ext {
	case ".mp3":
		decoded, err = mp3.DecodeF32(source)
	case ".ogg":
		decoded, err = vorbis.DecodeF32(source)
	default:
		return nil, fmt.Errorf("unsupported compressed music format %q", ext)
	}
	if err != nil {
		return nil, err
	}

	const frameSize = 8 // Two float32 samples per frame.
	length := decoded.Length()
	if length < frameSize || decoded.SampleRate() <= 0 {
		return nil, fmt.Errorf("no audio in %s music stream", ext)
	}
	var stream io.ReadSeeker = decoded
	if decoded.SampleRate() != rate {
		stream = audio.ResampleF32(decoded, length, decoded.SampleRate(), rate)
		length, err = stream.Seek(0, io.SeekEnd)
		if err != nil {
			return nil, err
		}
		if _, err := stream.Seek(0, io.SeekStart); err != nil {
			return nil, err
		}
		if length < frameSize {
			return nil, fmt.Errorf("no audio after resampling %s music stream", ext)
		}
	}
	return audio.NewInfiniteLoopF32(stream, length), nil
}

// PlayMusic switches to a looping track, without restarting the current
// one when moving between menus that inherit it. An empty path stops playback.
func (audio *AudioManager) PlayMusic(path string) error {
	if path == audio.musicPath {
		return nil
	}
	audio.StopMusic()
	if path == "" {
		return nil
	}
	file, err := data.LoadFile(path)
	if err != nil {
		return err
	}
	defer func() {
		if audio.musicFile != file {
			_ = file.Close()
		}
	}()

	ext := musicExtension(path)
	compressed := ext == ".mp3" || ext == ".ogg"
	var stream io.Reader
	if compressed {
		stream, err = decodeCompressedMusic(ext, file, audio.context.SampleRate())
	} else {
		stream, err = decodeTracker(ext, file, audio.context.SampleRate())
	}
	if err != nil {
		return err
	}
	player, err := audio.context.NewPlayerF32(stream)
	if err != nil {
		return err
	}
	audio.music, audio.musicPath = player, path
	if compressed {
		audio.musicFile = file
	}
	musicSettings.track(player)
	player.Play()
	return nil
}

func (audio *AudioManager) PauseMusic() {
	if audio.music != nil {
		audio.music.Pause()
	}
}

func (audio *AudioManager) ResumeMusic() {
	if audio.music != nil {
		audio.music.Play()
	}
}

func (audio *AudioManager) StopMusic() {
	if audio.music != nil {
		musicSettings.untrack(audio.music)
		_ = audio.music.Close()
		audio.music, audio.musicPath = nil, ""
	}
	if audio.musicFile != nil {
		_ = audio.musicFile.Close()
		audio.musicFile = nil
	}
}

// A level's (music ...) entries can name tracks or patterns relative to music/
// or to the data root. With no entries, choose from the soundtrack directory.
func (audio *AudioManager) playLevelMusic(patterns []string) {
	if audio.context == nil {
		return
	}
	var candidates []string
	dataRoot := data.DataPath("")
	for _, pattern := range patterns {
		for _, root := range []string{"music", "."} {
			matches, err := filepath.Glob(filepath.Join(dataRoot, root, pattern))
			if err != nil {
				log.Printf("Level music pattern %q: %v", pattern, err)
			}
			candidates = append(candidates, matches...)
		}
	}
	if len(patterns) == 0 {
		candidates, _ = filepath.Glob(filepath.Join(dataRoot, "music", "*"))
	}
	rand.Shuffle(len(candidates), func(i, j int) { candidates[i], candidates[j] = candidates[j], candidates[i] })
	for _, candidate := range candidates {
		if supportedMusic(candidate) {
			path, err := filepath.Rel(dataRoot, candidate)
			if err != nil {
				continue
			}
			if err := audio.PlayMusic(path); err == nil {
				return
			} else {
				log.Printf("Level music %q: %v", path, err)
			}
		}
	}
}
