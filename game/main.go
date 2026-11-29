package main

import (
    "log"
    "fmt"

    "github.com/kazzmir/paintown/game/lib/coroutine"
    "github.com/kazzmir/paintown/game/paintown"
    "github.com/kazzmir/paintown/game/data"

    "github.com/hajimehoshi/ebiten/v2"
    "github.com/hajimehoshi/ebiten/v2/audio"
)

type Engine struct {
    Coroutine *coroutine.Coroutine
    Drawer func(*ebiten.Image)
}

func makeRunMenu(setDraw func(drawer data.DrawFunc) data.DrawFunc, audioContext *audio.Context) (func (yield coroutine.YieldFunc) error, error) {
    root, err := paintown.LoadMenu("menu/main.txt", nil)
    if err != nil {
        return nil, err
    }
    backgroundPng, err := data.LoadPng("menu/paintown.png")
    if err != nil {
        return nil, err
    }
    background := ebiten.NewImageFromImage(backgroundPng)
    sounds := paintown.MakeAudioManager(audioContext)
    play := func(path string) {
        if err := sounds.PlaySound(path); err != nil {
            log.Printf("Menu sound: %v", err)
        }
    }

    logic := func(yield coroutine.YieldFunc) error {
        current := root
        var stack []*paintown.Menu
        defer sounds.StopMusic()
        playMusic := func() {
            if err := sounds.PlayMusic(current.MusicPath); err != nil {
                log.Printf("Menu music %q: %v", current.MusicPath, err)
            }
        }
        playMusic()
        drawer := func(screen *ebiten.Image) { current.Draw(screen) }
        oldDrawer := setDraw(drawer)
        defer setDraw(oldDrawer)
        backToMenu := fmt.Errorf("back to menu")
        gameYield := func() error {
            if err := yield(); err != nil { return err }
            if paintown.ReadMenuInput().Back { return backToMenu }
            return nil
        }
        adventure := func(withBuddies bool) error {
            player, err := paintown.ChooseCharacterFor(gameYield, background, setDraw, "Choose Your Character")
            if err != nil { return err }
            sounds.PauseMusic()
            defer sounds.ResumeMusic()
            session := paintown.NewArcadeSession()
            if withBuddies {
                var buddies []*paintown.PaintownCharacter
                count := paintown.NPCBuddyCount()
                for i := range count {
                    buddy, err := paintown.ChooseCharacterFor(gameYield, background, setDraw, fmt.Sprintf("Choose AI Buddy %d of %d", i+1, count))
                    if err != nil { return err }
                    buddies = append(buddies, buddy)
                }
                session.SetBuddies(buddies...)
            }
            for i := range 10 {
                if err := session.RunLevel(player, yield, setDraw, fmt.Sprintf("paintown/levels/%v.txt", i+1), audioContext); err != nil { return err }
            }
            return nil
        }
        for {
            current.Update()
            input := paintown.ReadMenuInput()
            if input.Down {
                if current.Move(1) { play(current.SelectSound) }
            }
            if input.Up {
                if current.Move(-1) { play(current.SelectSound) }
            }
            if input.Left && current.Adjust(-1) { play(current.SelectSound) }
            if input.Right && current.Adjust(1) { play(current.SelectSound) }
            if input.Back {
                play(current.BackSound)
                if len(stack) == 0 { return ebiten.Termination }
                current = stack[len(stack)-1]
                stack = stack[:len(stack)-1]
                playMusic()
            } else if input.Confirm && len(current.Options) > 0 {
                option := current.Options[current.Selected]
                play(current.OKSound)
                switch option.Kind {
                case "menu", "gibs", "font-select", "sound", "music", "lives", "npc", "credits":
                    next, err := current.OpenSubmenu(option)
                    if err != nil {
                        log.Printf("Menu: %v", err)
                        current.Notice = "Could not open this menu"
                    } else {
                        stack = append(stack, current)
                        current = next
                        playMusic()
                    }
                case "set-gibs", "set-font", "set-font-width", "set-font-height", "invincible":
                    current.ApplySetting(option)
                case "notice", "slider":
                    // Informational entries (such as an empty font list).
                case "quit":
                    return ebiten.Termination
                case "adventure", "adventure-cpu":
                    err := adventure(option.Kind == "adventure-cpu")
                    if err == paintown.ErrReturnToMainMenu {
                        current = root
                        stack = nil
                        playMusic()
                    }
                    setDraw(drawer)
                    if err != nil && err != backToMenu && err != paintown.ErrReturnToMainMenu { return err }
                default:
                    current.Notice = option.Name + " is not implemented yet"
                }
            }
            if err := yield(); err != nil { return err }
        }
    }
    return logic, nil
}

func MakeEngine() (*Engine, error) {
    var engine *Engine

    setDraw := func(drawer data.DrawFunc) data.DrawFunc {
        old := engine.Drawer
        engine.Drawer = drawer
        return old
    }

    audioContext := audio.NewContext(44100)

    menuLogic, err := makeRunMenu(setDraw, audioContext)

    if err != nil {
        return nil, err
    }

    engine = &Engine{
        Coroutine: coroutine.MakeCoroutine(menuLogic),
        Drawer: func(screen *ebiten.Image) {
        },
    }

    return engine, nil
}

func (engine *Engine) Update() error {
    paintown.UpdateInput()
    return engine.Coroutine.Run()
}

func (engine *Engine) Draw(screen *ebiten.Image) {
    engine.Drawer(screen)
}

func (engine *Engine) Layout(outsideWidth, outsideHeight int) (screenWidth, screenHeight int) {
    return data.ScreenWidth, data.ScreenHeight
}

func main(){
    log.SetFlags(log.Ldate | log.Lmicroseconds | log.Lshortfile)

    ebiten.SetWindowSize(1024, 768)
    ebiten.SetWindowTitle("Paintown")
    ebiten.SetWindowResizingMode(ebiten.WindowResizingModeEnabled)
    ebiten.SetTPS(90)

    engine, err := MakeEngine()
    if err != nil {
        log.Printf("Error: %v", err)
        return
    }

    err = ebiten.RunGame(engine)
    if err != nil {
        log.Printf("Error: %v", err)
    }
}
