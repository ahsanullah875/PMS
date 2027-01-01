package ui

import (
	"testing"

	"fyne.io/fyne/v2"
	"fyne.io/fyne/v2/widget"
)

func TestLoginFocusEnterAndInlineError(t *testing.T) {
	g := newGUI(t)
	g.setup("owner", "The Owner", "OwnerPass123")

	root := g.content()
	username := findEntryByPlaceholder(root, "Username")
	password := findEntryByPlaceholder(root, "Password")
	if username == nil || password == nil {
		t.Fatal("login fields are missing")
	}
	if g.ui.win.Canvas().Focused() != username {
		t.Fatal("username should be focused when Login opens")
	}

	username.OnSubmitted(username.Text)
	if g.ui.win.Canvas().Focused() != password {
		t.Fatal("Enter in username should focus password")
	}

	password.SetText("WrongPass999")
	password.OnSubmitted(password.Text)
	var visibleError bool
	walk(g.content(), func(o fyne.CanvasObject) {
		if label, ok := o.(*widget.Label); ok && label.Importance == widget.DangerImportance && label.Text != "" && label.Visible() {
			visibleError = true
		}
	})
	if !visibleError {
		t.Fatal("failed login should show its error below the form")
	}
}
