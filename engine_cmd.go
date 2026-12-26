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
usb-llms engine use NAME            run downloaded models on ollama, omni, shimmy, python, colibri, mistralrs
                                    or brutal
usb-llms engine use NAME ID         use strata, exo or kt, which run their own models, with model ID
usb-llms engine install NAME        put omni, shimmy, python, colibri, mistralrs or brutal on this drive (online)
usb-llms engine ane on|off          let brutal read long prompts on a Mac's Neural Engine
usb-llms engine stop                stop the engines usb-llms started`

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
			case n == engines.Exo || n == engines.KT:
				state = color.Gray.Sprint("connects")
			default:
				if _, ok := engines.Binary(d, n); ok {
					state = color.Green.Sprint("installed")
					if need := engines.Needs(d, n); need != "" {
						state = color.Yellow.Sprint("needs " + need)
					}
				} else {
					state = color.Gray.Sprint("not installed")
				}
				if s, ok := engines.Running(d, n); ok {
					state += color.Gray.Sprintf("  running %s on :%d", s.Model, s.Port)
				}
			}
			fmt.Printf("%s %-9s %-24s %s\n", mark, n, state, color.Gray.Sprint(engines.About(n)))
		}
		fmt.Println(color.Gray.Sprint("usb-llms engine use NAME switches; engine install NAME adds one."))
		return nil
	case "use":
		if len(args) < 1 || len(args) > 2 {
			return errors.New("usb-llms engine use ollama|omni|shimmy|python|colibri|mistralrs|brutal, or strata|exo|kt ID")
		}
		n, err := engines.Parse(args[0])
		if err != nil {
			return err
		}
		if engines.OwnModels(n) != (len(args) == 2) {
			if engines.OwnModels(n) {
				return fmt.Errorf("%s runs its own models: usb-llms engine use %s ID (its /v1/models lists the ids)", n, n)
			}
			return fmt.Errorf("%s runs the drive's models; it takes no model id", n)
		}
		if _, ok := engines.Binary(d, n); n != engines.Ollama && !ok {
			if n == engines.Strata {
				fmt.Println(color.Yellow.Sprint("strata isn't installed on this computer: https://github.com/Niko1221/Strata"))
			} else {
				fmt.Println(color.Yellow.Sprintf("%s isn't on this drive yet: usb-llms engine install %s", n, n))
			}
		}
		cfg, err := d.LoadConfig()
		if err != nil {
			return err
		}
		cfg.Engine = string(n)
		cfg.EngineModel = ""
		if len(args) == 2 {
			cfg.EngineModel = args[1]
		}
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
			return errors.New("usb-llms engine install omni|shimmy|python|colibri|mistralrs|brutal")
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
	case "ane":
		if len(args) != 1 || (args[0] != "on" && args[0] != "off") {
			return errors.New("usb-llms engine ane on|off")
		}
		if args[0] == "on" && !engines.HasANE() {
			return errors.New("this computer has no Neural Engine; Apple silicon Macs do")
		}
		cfg, err := d.LoadConfig()
		if err != nil {
			return err
		}
		cfg.ANE = args[0] == "on"
		if err := d.SaveConfig(cfg); err != nil {
			return err
		}
		fmt.Printf("%s Neural Engine %s for brutal\n", color.Green.Sprint("ok"), args[0])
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
