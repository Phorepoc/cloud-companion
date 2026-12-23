// Copyright The Phorepoc Authors
// SPDX-License-Identifier: AGPL-3.0-only

package host

// What the pages say about Tailscale. Settings, Tailscale (web/src/pages/TailscalePage.vue) and the setup page (setup.html) show
// the same states in the same words, from here.

// TailscaleWords is a state for a person: what it is and what to do. In Text, Steps and After, **so** is bold and [so](https://...)
// a link.
type TailscaleWords struct {
	Kind  string          `json:"kind"` // wait (nothing to do), ask (something to do), ok, bad
	Title string          `json:"title"`
	Text  string          `json:"text"`
	Steps []TailscaleStep `json:"steps,omitempty"`
	Link  *TailscaleLink  `json:"link,omitempty"`  // the page to open for it
	After string          `json:"after,omitempty"` // what comes next
	// Connect is the button that starts a sign-in, in the states that need one
	Connect string `json:"connect,omitempty"`
}

type TailscaleStep struct {
	Text string `json:"text"`
	Done bool   `json:"done,omitempty"`
}

type TailscaleLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

const (
	tailscaleAdmin = "https://console.tailscale.com/admin/"

	// the address at home needs nothing from Tailscale: said wherever Tailscale is what fails
	tailscaleHome      = "If Tailscale has a problem, use the address you use at home. It has this server's own certificate and doesn't need Tailscale."
	tailscaleHomePlain = "HTTPS is turned off in Settings, Features, so Tailscale's address is the only one with HTTPS. Turn HTTPS on there to have a second way in if Tailscale has a problem."
)

// TailscaleForm is the help beside the fields of the sign-in.
type TailscaleForm struct {
	NameHelp string `json:"nameHelp"`
	KeyHelp  string `json:"keyHelp"`
	KeyHow   string `json:"keyHow"`
}

var tailscaleForm = TailscaleForm{
	NameHelp: "It becomes part of the address, and it's listed publicly when the address gets its certificate, so don't use anything personal.",
	KeyHelp:  "Used once to connect and then forgotten.",
	KeyHow:   "To make one, open [Tailscale's Keys page](" + tailscaleAdmin + "settings/keys) and select Generate auth key. Leave Reusable and Ephemeral off.",
}

func (st *TailscaleStatus) words() *TailscaleWords {
	w := func(kind, title, text string) *TailscaleWords {
		return &TailscaleWords{Kind: kind, Title: title, Text: text}
	}
	var x *TailscaleWords
	switch st.State {
	case "busy":
		return w("wait", "The server is changing its features", "This page continues when that's done.")
	case "starting":
		return w("wait", "Starting Tailscale", "One moment…")
	case "failing":
		return w("bad", "Tailscale isn't running", st.Message+". Settings, Features shows its log.")
	case "waiting":
		x = w("wait", "Sign in to Tailscale", "Open Tailscale's sign-in page here, or scan the code with your phone. Sign in or create an account there, then confirm that you want to connect this server.")
		x.Link = &TailscaleLink{"Open the sign-in page", st.AuthURL}
		x.After = "Waiting for you to sign in. This page continues by itself."
	case "approval":
		x = w("ask", "Approve this server in Tailscale", "Your tailnet only lets in devices that an admin has approved. Open the list of machines, find **"+st.Name+"**, open its menu and select **Approve**.")
		x.Link = &TailscaleLink{"Open Tailscale's machines", tailscaleAdmin + "machines"}
		x.After = "This page continues by itself."
	case "signed-out":
		x = w("ask", "Connect to Tailscale", "")
		x.Connect = "Connect"
	case "expired":
		x = w("bad", "The Tailscale sign-in has expired", "Your devices can't reach this server through Tailscale until you sign in again. The address stays the same.")
		x.Connect = "Sign in again"
	case "link-expired":
		x = w("bad", "That sign-in link has ended", "It may have expired or been used already. Get a new one and try again.")
		x.Connect = "Get a new link"
	case "stopped":
		x = w("bad", "Tailscale is switched off", "It was stopped on the server. Connect again to use it.")
		x.Connect = "Connect"
	case "offline":
		return w("bad", "Tailscale is offline", "This server can't reach Tailscale right now. Check its internet connection. It reconnects by itself.")
	case "connected":
		switch st.HTTPS {
		case "ready":
			return w("ok", "Connected", "Your devices with Tailscale can open this server here:")
		case "getting":
			return w("wait", "Getting the certificate", "This server is connected. Its HTTPS address is ready in a minute or so.")
		case "failed":
			return w("bad", "The certificate couldn't be created", "This server is connected, but its HTTPS address doesn't work yet. The server tries again every 15 minutes. After many tries or new names in a short time, it can take a day or two.")
		case "magicdns-off", "https-off":
			x = w("ask", "One more step: turn on HTTPS", "This server is connected. Its address needs two settings in your Tailscale account:")
			x.Steps = []TailscaleStep{{"MagicDNS: select **Enable MagicDNS**.", st.HTTPS == "https-off"}, {"HTTPS Certificates: select **Enable HTTPS**.", false}}
			x.Link = &TailscaleLink{"Open Tailscale's DNS page", tailscaleAdmin + "dns"}
			x.After = "Both are on that page. This page continues by itself when they are on."
		default: // tailscaleServe failed
			return w("bad", "Something went wrong", st.Message)
		}
	}
	return x
}
