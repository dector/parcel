package pages

// application is the view model for the inactive inspector template.
type application struct {
	sample                                                    bool
	name, version, buildDetails, bundle, releaseNotes, action string
}
