package gobale

// Row groups items into one explicit button row for Say and Show
type Row []any

// applyRows turns loose items into one row and every Row value into its own row
func applyRows(items []any, add func(row []any)) {
	var loose []any
	for _, it := range items {
		if r, ok := it.(Row); ok {
			if len(loose) > 0 {
				add(loose)
				loose = nil
			}
			add(r)
			continue
		}
		loose = append(loose, it)
	}
	if len(loose) > 0 {
		add(loose)
	}
}

// Say sends text to the current chat; items are buttons (one row, or several with Row)
func (c *Ctx) Say(text string, items ...any) (*Message, error) {
	s := c.Send().Text(text)
	applyRows(items, func(r []any) { s.Buttons(r...) })
	return s.Go()
}

// Show displays a screen: it edits the message when a button was pressed, otherwise it replies.
// The same handler can therefore serve both a command and its buttons.
func (c *Ctx) Show(text string, items ...any) (*Message, error) {
	if c.Callback != nil && c.Message != nil {
		e := c.Edit()
		if c.Message.Text == "" && c.Message.Kind() != KindText {
			e.Caption(text)
		} else {
			e.Text(text)
		}
		applyRows(items, func(r []any) { e.Buttons(r...) })
		if len(items) == 0 {
			e.ClearButtons()
		}
		return e.Go()
	}
	s := c.Reply().Text(text)
	applyRows(items, func(r []any) { s.Buttons(r...) })
	return s.Go()
}

// Toast answers a button press with a short notification
func (c *Ctx) Toast(text string) error { return c.Answer().Text(text).Go() }

// Alert answers a button press with a modal alert
func (c *Ctx) Alert(text string) error { return c.Answer().Text(text).Alert().Go() }
