package app

import (
	"context"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/plugins/updater"
	"github.com/egoist/mygo/plugins/updater/native"

	"mygo-music/internal/i18n"
)

// The update plugin's check and preferences, which tests swap: they don't
// use the plugin, whose functions panic without it.
var (
	checkForUpdates    = updater.CheckForUpdates
	updateChecks       = updater.AutomaticChecks
	setUpdateChecks    = updater.SetAutomaticChecks
	updateDownloads    = updater.AutomaticDownloads
	setUpdateDownloads = updater.SetAutomaticDownloads
	lastUpdateCheck    = updater.LastCheck
	checkAppRelease    = mygo.Updater.Check
)

var showUnpublishedAppUpdate = func(parent *mygo.Window) {
	go mygo.Dialog.Message(mygo.MessageOptions{
		Parent:  parent,
		Type:    mygo.MessageInfo,
		Message: T("No stable version of the custom player has been published yet"),
		Buttons: []string{T("Close")},
	})
}

func (a *app) checkAppUpdates() {
	if mygo.App.Name() != "MyGo Music Custom" {
		checkForUpdates()
		return
	}
	a.checkCustomAppUpdates()
}

func (a *app) checkCustomAppUpdates() {
	if a.checkingAppUpdate {
		return
	}
	a.checkingAppUpdate = true
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		_, err := checkAppRelease(ctx)
		a.post(func() {
			a.checkingAppUpdate = false
			// The updater keeps the sentinel for an empty tagged feed internal.
			if err == nil || !strings.HasPrefix(err.Error(), "mygo: checking for updates: no release is published in ") {
				checkForUpdates()
				return
			}
			parent := a.settingsWin
			if parent == nil {
				parent = a.win
			}
			showUnpublishedAppUpdate(parent)
		})
	}()
}

// useUpdater checks GitHub's releases for a new version soon after launch
// and then once a day, and offers it in an update window of native UI, in the
// listener's language as the app starts: the plugin takes it once. It must run
// before App.Run.
func (a *app) useUpdater(language string) {
	tag := "en"
	if language == i18n.Chinese {
		tag = "zh-Hans"
	}
	mygo.Use(native.New(updater.Options{Language: tag}))
	a.updates = true
	// A check or an answer in the update window changes what the settings
	// show.
	updater.OnChange(func() {
		if a.settingsWin != nil {
			a.settingsWin.Invalidate()
		}
	})
}
