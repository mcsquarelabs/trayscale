package ui

import (
	"cmp"
	"context"
	_ "embed"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"time"

	"codeberg.org/puregotk/puregotk/v4/adw"
	"codeberg.org/puregotk/puregotk/v4/gio"
	"codeberg.org/puregotk/puregotk/v4/gtk"
	"deedles.dev/trayscale/internal/gobj"
	"deedles.dev/trayscale/internal/gutil"
	"deedles.dev/trayscale/internal/locale"
	"deedles.dev/trayscale/internal/tsutil"
	"tailscale.com/tailcfg"
)

//go:embed servicespage.ui
var servicesPageXML string

var servicesPageClass = gobj.Widget[ServicesPage](gobj.WidgetSpec{
	Name:     "TrayscaleServicesPage",
	Parent:   adw.BinGLibType,
	Template: servicesPageXML,
})

// serviceEntry is one row of the services page. It's comparable so
// that gobj.List can tell which rows changed.
type serviceEntry struct {
	name  string // Without the "svc:" prefix.
	title string
	host  string // FQDN, without a trailing dot.
	ports string
	via   string // Hosting peers, if known.
	url   string // Empty if the service has no web port.
}

func compareServiceEntries(a, b serviceEntry) int {
	return cmp.Compare(a.name, b.name)
}

// ServicesPage lists the Tailscale Services (svc:...) visible to this
// node, which aren't machines and so don't get pages of their own.
type ServicesPage struct {
	gobj.Base

	app *App

	Page        *adw.StatusPage
	ServiceList *gtk.ListBox

	model    *gobj.List[serviceEntry]
	status   *tsutil.IPNStatus
	key      string // Routes the last fetch was for.
	fetching bool
	refetch  bool
	disposed bool
}

func NewServicesPage(a *App, status *tsutil.IPNStatus) *ServicesPage {
	page := servicesPageClass.New()
	page.app = a
	page.model = gobj.NewList(compareServiceEntries)
	gobj.BindListBox(page.ServiceList, page.model, page.row)
	setPlaceholder(page.ServiceList, locale.Get("No services."))
	page.Update(status)
	return page
}

// HasServices reports whether there is anything to list.
func (page *ServicesPage) HasServices() bool {
	return page.model.Len() > 0
}

func (page *ServicesPage) Actions() *gio.SimpleActionGroup {
	return nil
}

func (page *ServicesPage) Dispose() {
	page.disposed = true
	page.model.Unref()
}

func (page *ServicesPage) Bind(stackPage *adw.ViewStackPage) {
	stackPage.SetTitle(locale.Get("Services"))
	stackPage.SetIconName("network-server-symbolic")
}

func (page *ServicesPage) Update(s tsutil.Status) bool {
	status, ok := s.(*tsutil.IPNStatus)
	if !ok {
		return true
	}
	if !status.Online() {
		return false
	}
	page.status = status

	// Services are reached through routes that their hosts advertise,
	// so a change in those is the cue to fetch the list again.
	key := routesKey(status)
	if key == page.key {
		return true
	}
	page.key = key
	page.fetch()
	return true
}

// fetch gets the services in the background. A request made while one
// is in flight is folded into a single follow-up.
func (page *ServicesPage) fetch() {
	if page.fetching {
		page.refetch = true
		return
	}
	page.fetching = true

	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		services, err := tsutil.Services(ctx)

		gutil.IdleAdd(func() {
			page.fetching = false
			if page.disposed {
				return
			}
			if err != nil {
				slog.Error("get services", "err", err)
			} else {
				page.model.Set(serviceEntries(services, page.status))
				// The page is only in the sidebar while it has rows.
				if win := page.app.win; win != nil {
					win.applyLayout(win.ipn)
				}
			}
			if page.refetch {
				page.refetch = false
				page.fetch()
			}
		})
	}()
}

func (page *ServicesPage) row(e serviceEntry) *gtk.Widget {
	row := adw.NewActionRow()
	row.SetTitle(e.title)
	subtitle := []string{e.host}
	if e.ports != "" {
		subtitle = append(subtitle, e.ports)
	}
	if e.via != "" {
		subtitle = append(subtitle, locale.Get("via %v", e.via))
	}
	row.SetSubtitle(strings.Join(subtitle, " · "))
	row.SetSubtitleSelectable(true)

	if e.url != "" {
		open := gtk.NewButtonFromIconName("web-browser-symbolic")
		open.SetValign(gtk.AlignCenterValue)
		open.SetHasFrame(false)
		open.SetTooltipText(locale.Get("Open in Browser"))
		gutil.Connect(open, open.ConnectClicked, func(gtk.Button) {
			page.app.launchURI(e.url)
		})
		row.AddSuffix(&open.Widget)
		row.SetActivatableWidget(&open.Widget)
		open.Unref()
	}

	copyText := cmp.Or(e.url, e.host)
	copyButton := gtk.NewButtonFromIconName("edit-copy-symbolic")
	copyButton.SetValign(gtk.AlignCenterValue)
	copyButton.SetHasFrame(false)
	copyButton.SetTooltipText(locale.Get("Copy to Clipboard"))
	gutil.Connect(copyButton, copyButton.ConnectClicked, func(gtk.Button) {
		page.app.clip(copyText)
		page.app.win.Toast(locale.Get("Copied to clipboard"))
	})
	row.AddSuffix(&copyButton.Widget)
	if e.url == "" {
		row.SetActivatableWidget(&copyButton.Widget)
	}
	copyButton.Unref()

	return &row.Widget
}

// routesKey summarizes the routes peers advertise.
func routesKey(status *tsutil.IPNStatus) string {
	var routes []string
	for id, peer := range status.Peers {
		if !peer.Valid() {
			continue
		}
		for _, r := range peer.PrimaryRoutes().All() {
			routes = append(routes, string(id)+"="+r.String())
		}
	}
	slices.Sort(routes)
	return strings.Join(routes, ",")
}

// serviceEntries converts the services tailscaled reports into rows.
func serviceEntries(services map[tailcfg.ServiceName]tailcfg.ServiceDetails, status *tsutil.IPNStatus) []serviceEntry {
	suffix := magicDNSSuffix(status)
	entries := make([]serviceEntry, 0, len(services))
	for _, name := range slices.Sorted(maps.Keys(services)) {
		svc := services[name]
		label := name.WithoutPrefix()
		e := serviceEntry{
			name:  label,
			title: cmp.Or(svc.DisplayName, label),
			host:  label,
		}
		if suffix != "" {
			e.host = label + "." + suffix
		}

		ports := make([]string, 0, len(svc.Ports))
		var https, http bool
		for _, p := range svc.Ports {
			ports = append(ports, p.String())
			if p.Proto == 0 || p.Proto == 6 { // Any or TCP.
				https = https || portIn(p.Ports, 443)
				http = http || portIn(p.Ports, 80)
			}
		}
		e.ports = strings.Join(ports, ", ")
		switch {
		case https:
			e.url = "https://" + e.host
		case http:
			e.url = "http://" + e.host
		}

		e.via = strings.Join(serviceHosts(svc.Addrs, status), ", ")
		entries = append(entries, e)
	}
	return entries
}

func portIn(r tailcfg.PortRange, port uint16) bool {
	return r.First <= port && port <= r.Last
}

// serviceHosts returns the names of the peers that route any of addrs.
func serviceHosts(addrs []netip.Addr, status *tsutil.IPNStatus) []string {
	if status == nil {
		return nil
	}
	var hosts []string
	for _, peer := range status.Peers {
		if !peer.Valid() {
			continue
		}
		for _, r := range peer.PrimaryRoutes().All() {
			if slices.ContainsFunc(addrs, r.Contains) {
				hosts = append(hosts, peerName(peer))
				break
			}
		}
	}
	slices.Sort(hosts)
	return slices.Compact(hosts)
}

// magicDNSSuffix returns the tailnet's MagicDNS suffix, taken from this
// node's FQDN, without leading or trailing dots.
func magicDNSSuffix(status *tsutil.IPNStatus) string {
	if status == nil {
		return ""
	}
	self, ok := status.Self()
	if !ok {
		return ""
	}
	fqdn := strings.TrimSuffix(self.Name(), ".")
	_, suffix, found := strings.Cut(fqdn, ".")
	if !found {
		return ""
	}
	return suffix
}
