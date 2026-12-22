package engine_test

import (
	"bytes"
	"fmt"

	"github.com/WillBeebe/memoria/engine"
)

// The host hands a second process the book index and one conversation's
// reading position. Conversation scopes hold only numeric progress.
func ExampleView_Save() {
	host := engine.New()
	for scope, value := range map[string]string{
		"books/index":        "edition-3",
		"conversations/fred": "42",
		"conversations/anna": "19",
	} {
		if _, err := host.Publish(scope, 0, []byte(value)); err != nil {
			panic(err)
		}
	}
	grant, err := host.View("books/index", "conversations/fred")
	if err != nil {
		panic(err)
	}
	var snapshot bytes.Buffer
	if err := grant.Save(&snapshot); err != nil {
		panic(err)
	}

	// Even the receiving host has no copy of Anna's reading position.
	other, err := engine.Load(&snapshot)
	if err != nil {
		panic(err)
	}
	reader, err := other.View("books/index", "conversations/fred", "conversations/anna")
	if err != nil {
		panic(err)
	}
	for _, scope := range []string{"books/index", "conversations/fred", "conversations/anna"} {
		data, _, err := reader.Read(scope)
		if err == engine.ErrMissing {
			fmt.Println(scope, "absent")
		} else if err != nil {
			panic(err)
		} else {
			fmt.Println(scope, string(data))
		}
	}
	// Output:
	// books/index edition-3
	// conversations/fred 42
	// conversations/anna absent
}
