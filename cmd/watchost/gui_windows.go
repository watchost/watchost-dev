//go:build gui

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"github.com/tailscale/walk"
	ui "github.com/tailscale/walk/declarative"
	"github.com/watchost/watchost-dev/internal/s3sync"
)

const hasDesktop = true

func runDesktop() int {
	app, err := walk.InitApp()
	if err != nil {
		walk.MsgBox(nil, "watchost 启动失败", err.Error(), walk.MsgBoxIconError)
		return 1
	}

	settingsPath, settings, settingsErr := loadDesktopSettings()
	var window *walk.MainWindow
	var source, bucket, prefix, region, endpoint, profile, accessKey, secretKey *walk.LineEdit
	var pathStyle *walk.CheckBox
	var form *walk.Composite
	var start, cancel *walk.PushButton
	var status, summary *walk.Label
	var progress *walk.ProgressBar
	var details *walk.TextEdit
	var stop context.CancelFunc
	closing := false

	requestCancel := func() {
		if stop != nil {
			stop()
			cancel.SetEnabled(false)
			status.SetText("正在取消…")
		}
	}
	startSync := func() {
		if stop != nil {
			return
		}
		opts := s3sync.Options{
			Source: strings.TrimSpace(source.Text()), Bucket: strings.TrimSpace(bucket.Text()),
			Prefix: strings.TrimSpace(prefix.Text()), Region: strings.TrimSpace(region.Text()),
			Endpoint: strings.TrimSpace(endpoint.Text()), Profile: strings.TrimSpace(profile.Text()),
			PathStyle: pathStyle.Checked(), AccessKeyID: strings.TrimSpace(accessKey.Text()),
			SecretAccessKey: strings.TrimSpace(secretKey.Text()),
		}
		if err := opts.Validate(); err != nil {
			status.SetText("请检查配置")
			summary.SetText("")
			details.SetText(err.Error())
			return
		}

		ctx, cancelRun := context.WithCancel(context.Background())
		stop = cancelRun
		form.SetEnabled(false)
		start.SetEnabled(false)
		cancel.SetEnabled(true)
		progress.SetMarqueeMode(true)
		status.SetText("正在扫描并同步…")
		summary.SetText("")
		details.SetText("")
		cancel.SetFocus()

		go func() {
			defer cancelRun()
			var log desktopLog
			if settingsPath != "" {
				if err := saveDesktopSettings(settingsPath, opts); err != nil {
					fmt.Fprintln(&log, "无法保存配置", err)
				}
			}
			counts, code, err := s3sync.Run(ctx, opts, &log)
			if err != nil {
				fmt.Fprintln(&log, err)
			}
			wasCanceled := errors.Is(ctx.Err(), context.Canceled)
			app.Synchronize(func() {
				stop = nil
				if closing {
					window.Close()
					return
				}
				form.SetEnabled(true)
				start.SetEnabled(true)
				cancel.SetEnabled(false)
				progress.SetMarqueeMode(false)
				progress.SetValue(0)
				switch {
				case wasCanceled:
					status.SetText("已取消")
				case code == 0:
					status.SetText("同步完成")
				default:
					status.SetText("同步未完成")
				}
				if counts != nil {
					summary.SetText(fmt.Sprintf("已上传 %d    未变化 %d    已跳过 %d    失败 %d", counts.Uploaded, counts.Unchanged, counts.Skipped, counts.Failed))
				}
				output := log.buffer.String()
				if log.truncated {
					output += "\n详细日志超出显示上限。"
				}
				details.SetText(strings.ReplaceAll(output, "\n", "\r\n"))
				start.SetFocus()
			})
		}()
	}

	chooseFolder := func() {
		dialog := walk.FileDialog{Title: "选择要同步的文件夹"}
		selected, err := dialog.ShowBrowseFolder(window)
		if err != nil {
			walk.MsgBox(window, "选择文件夹", err.Error(), walk.MsgBoxIconError)
		} else if selected {
			source.SetText(dialog.FilePath)
		}
	}
	windowLayout := ui.MainWindow{
		AssignTo: &window, Title: "watchost", Size: ui.Size{Width: 690, Height: 655}, MinSize: ui.Size{Width: 540, Height: 540},
		Layout: ui.VBox{Margins: ui.Margins{Left: 18, Top: 16, Right: 18, Bottom: 16}, Spacing: 10},
		Children: []ui.Widget{
			ui.Composite{AssignTo: &form, Layout: ui.VBox{MarginsZero: true, Spacing: 10}, Children: []ui.Widget{
				ui.GroupBox{Title: "同步配置", Layout: ui.Grid{Columns: 2, Spacing: 7}, Children: []ui.Widget{
					ui.Label{Text: "源目录"},
					ui.Composite{Layout: ui.HBox{MarginsZero: true}, Children: []ui.Widget{
						ui.LineEdit{AssignTo: &source, Text: settings.Source, CueBanner: "留空使用当前用户的桌面", Accessibility: ui.Accessibility{Name: "源目录"}},
						ui.PushButton{Text: "浏览…", OnClicked: chooseFolder},
					}},
					ui.Label{Text: "存储桶"}, ui.LineEdit{AssignTo: &bucket, Text: settings.Bucket, CueBanner: "例如 my-backups", Accessibility: ui.Accessibility{Name: "存储桶"}},
					ui.Label{Text: "对象前缀"}, ui.LineEdit{AssignTo: &prefix, Text: settings.Prefix, CueBanner: "例如 desktop/pc01", Accessibility: ui.Accessibility{Name: "对象前缀"}},
					ui.Label{Text: "区域"}, ui.LineEdit{AssignTo: &region, Text: settings.Region, CueBanner: "例如 us-east-1", Accessibility: ui.Accessibility{Name: "区域"}},
					ui.Label{Text: "S3 端点"}, ui.LineEdit{AssignTo: &endpoint, Text: settings.Endpoint, CueBanner: "留空使用 AWS S3", Accessibility: ui.Accessibility{Name: "S3 端点"}},
					ui.CheckBox{AssignTo: &pathStyle, Text: "使用路径式寻址", Checked: settings.PathStyle, ColumnSpan: 2},
				}},
				ui.GroupBox{Title: "访问凭证", Layout: ui.Grid{Columns: 2, Spacing: 7}, Children: []ui.Widget{
					ui.Label{Text: "AWS 配置名称"}, ui.LineEdit{AssignTo: &profile, Text: settings.Profile, CueBanner: "留空使用默认配置", Accessibility: ui.Accessibility{Name: "AWS 配置名称"}},
					ui.Label{Text: "Access Key ID"}, ui.LineEdit{AssignTo: &accessKey, CueBanner: "可选", Accessibility: ui.Accessibility{Name: "Access Key ID"}},
					ui.Label{Text: "Secret Access Key"}, ui.LineEdit{AssignTo: &secretKey, PasswordMode: true, Accessibility: ui.Accessibility{Name: "Secret Access Key"}},
				}},
			}},
			ui.Composite{Layout: ui.HBox{MarginsZero: true}, Children: []ui.Widget{
				ui.Label{AssignTo: &status, Text: "就绪"}, ui.HSpacer{},
				ui.PushButton{AssignTo: &start, Text: "开始同步", OnClicked: startSync},
				ui.PushButton{AssignTo: &cancel, Text: "取消同步", Enabled: false, OnClicked: requestCancel},
			}},
			ui.ProgressBar{AssignTo: &progress, Accessibility: ui.Accessibility{Name: "同步进度"}},
			ui.Label{AssignTo: &summary, Text: "已上传 0    未变化 0    已跳过 0    失败 0"},
			ui.TextEdit{AssignTo: &details, ReadOnly: true, VScroll: true, MinSize: ui.Size{Height: 90}, Accessibility: ui.Accessibility{Name: "同步日志"}},
		},
	}
	if err := windowLayout.Create(); err != nil {
		walk.MsgBox(nil, "watchost 启动失败", err.Error(), walk.MsgBoxIconError)
		return 1
	}
	if settingsErr != nil && !errors.Is(settingsErr, os.ErrNotExist) {
		details.SetText("无法读取上次的配置\r\n" + settingsErr.Error())
	}
	window.Closing().Attach(func(canceled *bool, reason walk.CloseReason) {
		if stop != nil {
			*canceled = true
			closing = true
			requestCancel()
		}
	})
	return app.Run()
}

type desktopLog struct {
	buffer    strings.Builder
	truncated bool
}

// shortcut: cap the on-screen log at 48 KiB, add a log file if longer logs are needed.
func (log *desktopLog) Write(data []byte) (int, error) {
	if log.truncated || log.buffer.Len()+len(data) > 48*1024 {
		log.truncated = true
		return len(data), nil
	}
	return log.buffer.Write(data)
}
