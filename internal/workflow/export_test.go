package workflow

// Look wakes every run, as its timer does.
func Look(d *Driver) {
	for _, a := range d.all() {
		poke(a)
	}
}
