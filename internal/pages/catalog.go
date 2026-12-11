package pages

import (
	_ "embed"
	"net/http"
)

//go:embed catalog.css
var catalogCSS string

func CatalogStyles() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		_, _ = w.Write([]byte(catalogCSS))
	})
}

// UNREVIEWED: application is a mock view model, not an agreed domain model.
type application struct {
	name, icon, version, platform, updated, channel string
	buildDetails, bundle, releaseNotes, action      string
}

var mockApplications = []application{
	{
		name: "Warehouse Scanner", icon: "qr_code_scanner", version: "v2.14.0 (482)", platform: "Android", updated: "14m ago", channel: "Prod",
		buildDetails: "Android APK · 42.8 MB", bundle: "com.acme.warehouse.scanner",
		releaseNotes: "Added Zebra TC52 hardware trigger support and offline SQLite manifest queue.", action: "Install APK",
	},
	{
		name: "CoreAPI Explorer", icon: "terminal", version: "v4.3.1", platform: "Web", updated: "1h ago", channel: "Prod",
		buildDetails: "Web App · Cloudflare Edge", bundle: "coreapi.internal.acme.io",
		releaseNotes: "Internal GraphQL and REST endpoint inspector for staging and production clusters.", action: "Launch Web App",
	},
	{
		name: "FieldOps Mobile", icon: "engineering", version: "v3.8.0-rc2 (914)", platform: "iOS", updated: "3h ago", channel: "Beta",
		buildDetails: "iOS IPA · 68.4 MB", bundle: "com.acme.fieldops.ios",
		releaseNotes: "Updated iOS 18 MapKit clustering and background telemetry sync for field technicians.", action: "Install IPA",
	},
	{
		name: "Checkout QA", icon: "point_of_sale", version: "v5.1.0-nightly (1204)", platform: "Android", updated: "42m ago", channel: "Nightly",
		buildDetails: "Android APK · 51.2 MB", bundle: "com.acme.checkout.qa",
		releaseNotes: "Sandbox POS terminal build with mock NFC tap-to-pay and receipt printer emulator.", action: "Install APK",
	},
	{
		name: "Staff Portal", icon: "badge", version: "v2.9.4", platform: "Web", updated: "Yesterday", channel: "Prod",
		buildDetails: "Web App · SSO Protected", bundle: "staff.internal.acme.io",
		releaseNotes: "Employee directory, hardware provisioning requests, and VPN certificate renewal.", action: "Launch Web App",
	},
	{
		name: "Storefront Reviewer", icon: "storefront", version: "v1.19.2 (308)", platform: "iOS", updated: "Dec 10", channel: "Prod",
		buildDetails: "iOS IPA · 54.1 MB", bundle: "com.acme.storefront.review",
		releaseNotes: "Pre-release merchandising previewer with feature-flag toggles for product reviews.", action: "Install IPA",
	},
}
