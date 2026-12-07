// Package blocklist holds curated default domain lists for services known to
// be affected by DPI in Turkey.
package blocklist

// Category is a group of related services, selectable in the CLI.
type Category struct {
	// Title is the name shown to the user.
	Title string
	// Domains are the domains to bypass for this category.
	Domains []string
}

// Categories returns the default curated categories.
func Categories() []Category {
	return []Category{
		{
			Title: "Discord",
			// Plain domains are enough: tpws also matches their subdomains.
			Domains: []string{
				"discord.com",
				"discord.gg",
				"discordapp.com",
			},
		},
		// Add only verified, actually affected services: a false positive
		// sends unaffected traffic through the desync path.
	}
}
