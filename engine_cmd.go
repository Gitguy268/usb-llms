package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/gookit/color"

	"github.com/Gitguy268/usb-llms/internal/drive"
	"github.com/Gitguy268/usb-llms/internal/engines"
	"github.com/Gitguy268/usb-llms/internal/netguard"
)

// Plain terminal output gets colour only on a terminal, and never with NO_COLOR set.
func init() {
	if st, err := os.Stdout.Stat(); err != nil || st.Mode()&os.ModeCharDevice == 0 {
		color.Enable = false
	}
}

const engineHelp = `usb-llms engine                     list the engines and which one runs models
usb-llms engine use NAME            run downloaded models on ollama, omni, shimmy or python
usb-llms engine install NAME        put omni, shimmy or the Python engine on this drive (online)
usb-llms engine stop                stop the omni, shimmy and Python engines`

func engineCmd(d *drive.Drive, args []string) error {
	sub := ""
	if len(args) > 0 {
		sub, args = args[0], args[1:]
	}
	switch sub {
	case "", "ls":
		current := engines.Current(d)
		for _, n := range engines.All {
			mark, state := " ", ""
			if n == current {
				mark = color.Green.Sprint("*")
			}
			switch {
			case n == engines.Ollama:
				state = color.Green.Sprint("built in")
			default:
				if _, ok := engines.Binary(d, n); ok {
					state = color.Green.Sprint("installed")
				} else {
					state = color.Gray.Sprint("not installed")
				}
				if s, ok := engines.Running(d, n); ok {
					state += color.Gray.Sprintf("  running %s on :%d", s.Model, s.Port)
				}
			}
			fmt.Printf("%s %-7s %-24s %s\n", mark, n, state, color.Gray.Sprint(engines.About(n)))
		}
		fmt.Println(color.Gray.Sprint("usb-llms engine use NAME switches; engine install NAME adds one."))
		return nil
	case "use":
		if len(args) != 1 {
			return errors.New("usb-llms engine use ollama|omni|shimmy|python")
		}
		n, err := engines.Parse(args[0])
		if err != nil {
			return err
		}
		if _, ok := engines.Binary(d, n); n != engines.Ollama && !ok {
			fmt.Println(color.Yellow.Sprintf("%s isn't on this drive yet: usb-llms engine install %s", n, n))
		}
		cfg, err := d.LoadConfig()
		if err != nil {
			return err
		}
		cfg.Engine = string(n)
		if n == engines.Ollama {
			cfg.Engine = ""
		}
		if err := d.SaveConfig(cfg); err != nil {
			return err
		}
		fmt.Printf("%s downloaded models now run on %s\n", color.Green.Sprint("ok"), n)
		return nil
	case "install":
		if len(args) != 1 {
			return errors.New("usb-llms engine install omni|shimmy|python")
		}
		n, err := engines.Parse(args[0])
		if err != nil {
			return err
		}
		if n == engines.Ollama {
			return errors.New("Ollama comes with usb-llms setup")
		}
		last := -1
		progress := func(done, total int64) {
			if total > 0 && int(done*20/total) != last {
				last = int(done * 20 / total)
				fmt.Printf("\r  %3d%%", done*100/total)
			}
		}
		if err := engines.Install(context.Background(), d, netguard.Client(d.Online()), n, os.Stdout, progress); err != nil {
			return err
		}
		fmt.Printf("\r%s %s is on the drive for %s\n", color.Green.Sprint("installed"), n, drive.Platform())
		return nil
	case "stop":
		for _, n := range engines.Extra {
			_ = engines.Stop(d, n)
		}
		return nil
	case "help", "-h", "--help":
		fmt.Println(engineHelp)
		return nil
	}
	return fmt.Errorf("unknown engine command %q\n%s", sub, engineHelp)
}
