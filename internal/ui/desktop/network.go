package desktop

import (
	"context"
	"errors"
	"fmt"
	"image/color"
	"strings"
	"time"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/canvas"
	"fyne.io/fyne/v2/container"
	"fyne.io/fyne/v2/theme"
	"fyne.io/fyne/v2/widget"

	"github.com/muumif/openlog/internal/app"
	"github.com/muumif/openlog/internal/config"
	"github.com/muumif/openlog/internal/network"
)

// discoverEvery is how often the chooser looks for servers on the LAN,
// and discoverWait how long it waits for their answers.
const (
	discoverEvery = 2 * time.Second
	discoverWait  = 800 * time.Millisecond
)

// ---- log chooser: network servers ----

// serversCard lists the OpenLog servers found on the LAN and connects to
// one by address.
type serversCard struct {
	c       *chooser
	list    *fyne.Container
	content fyne.CanvasObject
	cancel  context.CancelFunc
	shown   string // what the list shows, to skip identical refreshes
}

func newServersCard(c *chooser) *serversCard {
	sc := &serversCard{c: c, list: container.NewVBox()}
	connect := widget.NewButtonWithIcon("Connect to server…", theme.ComputerIcon(), c.u.connectDialog)
	sc.setServers(nil)
	sc.content = Panel("Network servers", "", container.NewBorder(nil, nil, nil, container.NewVBox(connect), sc.list))
	return sc
}

// start looks for servers until stop.
func (sc *serversCard) start() {
	ctx, cancel := context.WithCancel(context.Background())
	sc.cancel = cancel
	find := sc.c.u.discover
	sc.c.u.runLoop(func() {
		for ctx.Err() == nil {
			found, _ := find(ctx, discoverWait)
			if ctx.Err() != nil {
				return
			}
			fyne.Do(func() { sc.setServers(found) })
			select {
			case <-ctx.Done():
			case <-time.After(discoverEvery):
			}
		}
	})
}

func (sc *serversCard) stop() {
	if sc.cancel != nil {
		sc.cancel()
	}
}

// setServers shows the servers found.
func (sc *serversCard) setServers(found []network.ServerInfo) {
	var key strings.Builder
	for _, si := range found {
		fmt.Fprintf(&key, "%+v\n", si)
	}
	if key.String() == sc.shown && sc.shown != "" {
		return
	}
	sc.shown = key.String()
	sc.list.RemoveAll()
	if len(found) == 0 {
		hint := widget.NewLabel("Looking for OpenLog servers on this network…  A server elsewhere: Connect to server…")
		hint.Importance = widget.LowImportance
		sc.list.Add(hint)
	}
	for _, si := range found {
		icon := theme.ComputerIcon()
		if si.Auth {
			icon = theme.AccountIcon() // a password is needed
		}
		text := fmt.Sprintf("%s   %s   %d stations, %d QSOs   %s", si.Name, si.Contest, si.Stations, si.QSOs, si.Addr)
		if si.Auth {
			text += "   (password)"
		}
		b := widget.NewButtonWithIcon(text, icon, func() { sc.c.u.joinServer(si.Addr, "", si.Auth) })
		b.Alignment = widget.ButtonAlignLeading
		b.Importance = widget.LowImportance
		sc.list.Add(b)
	}
	sc.list.Refresh()
	if sc.content != nil {
		sc.content.Refresh()
		if c := sc.c.content; c != nil {
			c.Refresh() // the card above the other two grows with the list
		}
	}
}

// connectDialog asks for a server's address (and password) and joins it.
func (u *UI) connectDialog() {
	cfg := u.Manager.Settings()
	addr, pw, id := newTextEntry(), newPasswordEntry(), newTextEntry()
	addr.SetPlaceHolder("192.168.1.10 or host:port")
	addr.SetText(cfg.Network.LastServer)
	pw.SetPlaceHolder("if the server has one")
	id.SetText(u.Manager.StationID())
	formDialog(u.Window, "Connect to server", "Connect", []*widget.FormItem{
		widget.NewFormItem("Server address", addr),
		widget.NewFormItem("Password", pw),
		widget.NewFormItem("Station ID", id),
	}, fyne.NewSize(480, 260), func() {
		sid := strings.ToUpper(strings.TrimSpace(id.Text))
		if !network.ValidStationID(sid) {
			u.showError(errors.New(network.ReasonBadID))
			return
		}
		if sid != u.Manager.StationID() {
			if err := u.Manager.UpdateSettings(func(s *config.Settings) { s.Network.StationID = sid }); err != nil {
				u.showError(err)
				return
			}
		}
		if strings.TrimSpace(addr.Text) == "" {
			u.showError(errors.New("enter the server's address"))
			return
		}
		u.joinServer(addr.Text, pw.Text, pw.Text != "")
	})
}

// joinServer connects to a server and shows its log. When the server
// wants a password and none was given, it asks for one.
func (u *UI) joinServer(addr, password string, needsPassword bool) {
	if needsPassword && password == "" {
		u.passwordDialog(addr, "")
		return
	}
	u.runTask(func() {
		err := u.Manager.Join(context.Background(), addr, password)
		fyne.Do(func() {
			var rej *network.RejectError
			switch {
			case errors.Is(err, network.ErrPasswordNeeded):
				u.passwordDialog(addr, "")
			case errors.As(err, &rej) && rej.Reason == network.ReasonPassword:
				u.passwordDialog(addr, "Wrong password. ")
			case err != nil:
				u.showError(fmt.Errorf("%s: %w", addr, err))
			default:
				u.showLog()
				if u.view != nil {
					u.view.entry.setStatus("joined the network server at " + addr)
				}
			}
		})
	})
}

func (u *UI) passwordDialog(addr, note string) {
	pw := newPasswordEntry()
	formDialog(u.Window, note+"Password for "+addr, "Connect", []*widget.FormItem{
		widget.NewFormItem("Password", pw),
	}, fyne.NewSize(420, 180), func() {
		if pw.Text != "" {
			u.joinServer(addr, pw.Text, true)
		}
	})
}

// ---- log view: Network window ----

// networkPanel is the Network window: the link's state, the stations on
// the network, refused changes and the chat.
type networkPanel struct {
	v         *logView
	state     *widget.Label
	stations  *widget.Label
	conflicts *fyne.Container
	chat      *widget.Label
	chatBox   *container.Scroll
	chatFlash *canvas.Rectangle // behind the chat, lit for a moment by a new line (flash)
	talk      *fieldEntry
	online    *menuButton
	content   fyne.CanvasObject
}

func newNetworkPanel(v *logView) *networkPanel {
	mono := fyne.TextStyle{Monospace: true}
	p := &networkPanel{v: v, state: widget.NewLabel(""), stations: widget.NewLabelWithStyle("", fyne.TextAlignLeading, mono),
		conflicts: container.NewVBox(), chat: widget.NewLabelWithStyle("", fyne.TextAlignLeading, mono)}
	p.chat.Wrapping = fyne.TextWrapWord
	p.chatBox = container.NewVScroll(p.chat)
	p.talk = newTextEntry()
	p.talk.SetPlaceHolder("message to all stations (@ID message: to one)")
	p.talk.OnSubmitted = func(text string) {
		if v.st.Net == nil {
			v.entry.setStatus("this log is not on a network server")
			return
		}
		to := ""
		if strings.HasPrefix(text, "@") {
			to, text, _ = strings.Cut(text[1:], " ")
		}
		if err := v.st.Net.SendChat(to, text); err != nil {
			v.entry.setStatus(err.Error())
			return
		}
		p.talk.SetText("")
	}
	p.online = newMenuButton("Go offline", nil, p.showMenu, p.toggleOnline)
	resync := newMenuButton("Compare logs", nil, p.showMenu, p.resync)
	top := container.NewVBox(container.NewBorder(nil, nil, nil, container.NewHBox(p.online, resync), p.state),
		p.stations, p.conflicts, widget.NewSeparator())
	p.chatFlash = canvas.NewRectangle(color.Transparent)
	p.content = newMenuArea(container.NewBorder(top, p.talk, nil, nil, container.NewStack(p.chatFlash, p.chatBox)), p.showMenu)
	return p
}

// chatFlashFor is how long the chat stays lit for a new line.
const chatFlashFor = 400 * time.Millisecond

// flash lights the chat once, for a line from another station.
func (p *networkPanel) flash() {
	p.chatFlash.FillColor = theme.Color(theme.ColorNameSelection)
	p.chatFlash.Refresh()
	p.v.u.runAfter(chatFlashFor, func() {
		fyne.Do(func() {
			p.chatFlash.FillColor = color.Transparent
			p.chatFlash.Refresh()
		})
	})
}

// toggleOnline goes offline or back online, or joins a server when the
// log is on none.
func (p *networkPanel) toggleOnline() {
	nl := p.v.st.Net
	if nl == nil {
		p.v.u.connectDialog()
		return
	}
	nl.SetOnline(nl.Status().State == app.NetOffline)
}

// resync compares the log with the server's.
func (p *networkPanel) resync() {
	if err := p.v.st.Resync(); err != nil {
		p.v.entry.setStatus(err.Error())
	}
}

// menu is the Network window's right-click menu: the same actions as
// its buttons, the chat, and the network settings.
func (p *networkPanel) menu() *fyne.Menu {
	var actions []*fyne.MenuItem
	if nl := p.v.st.Net; nl == nil {
		actions = []*fyne.MenuItem{fyne.NewMenuItem("Connect to a server…", p.v.u.connectDialog)}
	} else {
		label := "Go offline"
		if nl.Status().State == app.NetOffline {
			label = "Go online"
		}
		actions = []*fyne.MenuItem{
			fyne.NewMenuItem(label, p.toggleOnline),
			fyne.NewMenuItem("Compare logs", p.resync),
			fyne.NewMenuItem("Message to chat…", p.v.gabDialog),
		}
	}
	return joinMenus(actions, []*fyne.MenuItem{p.v.settingsItem("Network settings…", "Multi-op network")})
}

func (p *networkPanel) showMenu(ev *fyne.PointEvent) { p.v.popMenu(p.menu(), ev) }

// txFlag marks a transmitting radio in the station list.
func txFlag(tx bool) string {
	if tx {
		return " TX"
	}
	return ""
}

func (p *networkPanel) refresh() {
	nl := p.v.st.Net
	if nl == nil {
		p.state.SetText("Not on a network server. Join one from the log chooser (Log → New log…) or with ONLINE.")
		p.online.SetText("Connect…")
		p.stations.SetText("")
		p.chat.SetText("")
		p.conflicts.RemoveAll()
		return
	}
	st := nl.Status()
	text := ""
	switch st.State {
	case app.NetOnline:
		text = "Connected to " + st.Server
	case app.NetSyncing:
		text = "Catching up with " + st.Server + "…"
	case app.NetConnecting:
		text = "Connecting to " + orDash(st.Server) + " (" + st.Addr + ")…"
	default:
		text = "Offline"
		if st.Err != "" {
			text += ": " + st.Err
		}
	}
	if st.Pending > 0 {
		text += fmt.Sprintf("   %d changes to send", st.Pending)
	}
	p.state.SetText(text)
	if st.State == app.NetOffline {
		p.online.SetText("Go online")
	} else {
		p.online.SetText("Go offline")
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%-10s %-8s %4s %-5s %9s %-4s %5s\n", "Station", "Op", "Band", "Mode", "kHz", "", "QSOs")
	for _, s := range nl.Stations() {
		role, flag := network.RunRole(s.Running), txFlag(s.TX)
		if !s.Online {
			role, flag = "", " (off)"
		}
		fmt.Fprintf(&b, "%-10s %-8s %4s %-5s %9.1f %-4s %5d%s\n", s.ID, s.Operator, s.Band, s.Mode,
			network.KHzOf(s.FreqHz), role, s.QSOs, flag)
		if s.Online && s.HasRadio2() {
			role, flag = network.RunRole(s.Running2), txFlag(s.TX2)
			fmt.Fprintf(&b, "%-10s %-8s %4s %-5s %9.1f %-4s %5s%s\n", "  radio 2", "", s.Band2, s.Mode2,
				network.KHzOf(s.FreqHz2), role, "", flag)
		}
	}
	p.stations.SetText(strings.TrimRight(b.String(), "\n"))
	p.conflicts.RemoveAll()
	for _, c := range nl.Conflicts() {
		guid := c.GUID
		msg := widget.NewLabel(fmt.Sprintf("%s: changed at %s first, your change was not applied", c.Call, orDash(c.By)))
		msg.Importance = widget.WarningImportance
		again := newMenuButton("Re-apply", nil, p.showMenu, func() {
			if err := nl.Reapply(guid); err != nil {
				p.v.entry.setStatus(err.Error())
			}
			p.refresh()
		})
		p.conflicts.Add(container.NewBorder(nil, nil, nil, again, msg))
	}
	p.chat.SetText(network.ChatText(nl.Chat()))
	p.chatBox.Refresh()
	p.chatBox.ScrollToBottom()
}

func orDash(s string) string {
	if s == "" {
		return "—"
	}
	return s
}
