package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/egoist/mygo/ui"
)

const customNetEaseRepo = "9528apcx/mygo-music-netease-cloud-music"

var upstreamSources = [...]struct{ repo, label string }{
	{"egoist/mygo-music", N("Player upstream")},
	{"AkinoKaede/mygo-music-netease-cloud-music", N("NetEase plugin upstream")},
}

func upstreamCommits(client *http.Client, repo string) (int, error) {
	url := "https://api.github.com/repos/" + repo + "/compare/9528apcx:mygo-custom...main"
	response, err := client.Get(url)
	if err != nil {
		return 0, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return 0, fmt.Errorf("GitHub: %s", response.Status)
	}
	var comparison struct {
		Ahead *int `json:"ahead_by"`
	}
	if err := json.NewDecoder(response.Body).Decode(&comparison); err != nil {
		return 0, err
	}
	if comparison.Ahead == nil {
		return 0, fmt.Errorf("GitHub comparison has no ahead count")
	}
	return *comparison.Ahead, nil
}

func (a *app) upstreamUpdateRows(row settingsRow, p palette) {
	row(T("Upstream Updates"), T("Check for upstream changes that have not reached the custom branch"), func() {
		ui.Button(T("Check Upstream")).Key("check-upstream").Disabled(func() bool {
			a.updaterRev.Get()
			return a.checkingUpstream
		}).OnClick(func() {
			a.checkingUpstream = true
			bump(a.updaterRev)
			go func() {
				client := &http.Client{Timeout: 12 * time.Second}
				var status [len(upstreamSources)]string
				for i, source := range upstreamSources {
					ahead, err := upstreamCommits(client, source.repo)
					switch {
					case err != nil:
						status[i] = T("Unable to check GitHub")
					case ahead > 0:
						status[i] = Tf("%d upstream commits to merge", ahead)
					default:
						status[i] = T("Upstream is synced")
					}
				}
				a.post(func() {
					a.upstreamStatus = status
					a.checkingUpstream = false
					bump(a.updaterRev)
				})
			}()
		})
	})
	for i, source := range upstreamSources {
		if status := a.upstreamStatus[i]; status != "" {
			row(T(source.label), status, func() {})
		}
	}
	for _, lib := range a.allLibs {
		if lib.id != "netease-cloud-music" {
			continue
		}
		plug := pluginOf(lib)
		if plug == nil {
			continue
		}
		origin := plug.Origin()
		if origin == nil {
			row(T("Installed NetEase Plugin"), T("Installed locally · No automatic updates"), func() {})
			break
		}
		lib := lib
		row(T("Installed NetEase Plugin"), Tf("Update source: %s · %s", origin.Repo, origin.Version), func() {
			a.pluginUpdateError(lib, p)
			a.pluginUpdateButton(lib)
			ui.Button(T("Check for Plugin Updates")).Key("check-custom-netease").Disabled(func() bool {
				a.installer.rev.Get()
				return a.installer.checked[lib.id] == checking
			}).OnClick(func() {
				a.checkPluginUpdate(lib)
			})
		})
	}
}
