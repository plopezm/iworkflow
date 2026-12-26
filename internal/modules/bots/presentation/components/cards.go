package components

// pick returns yes when cond holds and no otherwise: the title of an editor is its new or its stored form.
func pick(cond bool, yes string, no string) string {
	if cond {
		return yes
	}
	return no
}
