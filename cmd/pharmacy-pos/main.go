// Command pharmacy-pos is the Pharmacy POS desktop application.
package main

import (
	"context"
	_ "embed"
	"errors"
	"flag"
	"fmt"
	"os"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/app"
	"fyne.io/fyne/v2/dialog"

	"pharmacy-pos/internal/host"
	"pharmacy-pos/internal/ui"
)

var version = "1.0.1"

//go:embed Icon.png
var iconPNG []byte

func main() {
	dataDirFlag := flag.String("data-dir", "", "folder for the database, backups and logs (default: your user configuration folder)")
	demo := flag.Bool("demo", false, "use a SEPARATE demo database (inside <data-dir>/demo) where sample data can be loaded from Settings")
	showVersion := flag.Bool("version", false, "print the version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println("pharmacy-pos", version)
		return
	}
	if err := run(*dataDirFlag, *demo); err != nil {
		if errors.Is(err, host.ErrAlreadyRunning) {
			showAlreadyRunning()
			return
		}
		fmt.Fprintln(os.Stderr, "pharmacy-pos:", err)
		os.Exit(1)
	}
}

func showAlreadyRunning() {
	a := app.NewWithID("com.pharmacypos.desktop.startup-error")
	w := a.NewWindow("Pharmacy POS")
	// Resize dialog to 420x200 and show proper message
	dialog.ShowError(fmt.Errorf("Pharmacy POS is already open. Please use the open window."), w)
	w.Resize(fyne.NewSize(420, 200))
	w.ShowAndRun()
	// Quit the app when OK is clicked
	a.Quit()
}

func run(dataDirFlag string, demo bool) error {
	dir, err := host.ResolveDataDir(dataDirFlag, demo)
	if err != nil {
		return err
	}
	ctx := context.Background()
	hostApp, notice, err := host.Open(ctx, host.Config{DataDir: dir, Demo: demo, Version: version})
	if err != nil {
		return err
	}

	appID := "com.pharmacypos.desktop"
	if demo {
		appID = "com.pharmacypos.desktop.demo"
	}
	a := app.NewWithID(appID)
	a.SetIcon(fyne.NewStaticResource("Icon.png", iconPNG))

	// Get the first message from the notice channel or use empty string if none
	startupNotice := ""
	select {
	case msg := <-notice:
		startupNotice = msg
	default:
	}

	ui.Run(a, hostApp.App, startupNotice, demo)
	if err := host.Close(ctx, hostApp, dir); err != nil {
		return fmt.Errorf("shut down pharmacy POS: %w", err)
	}
	return nil
}
