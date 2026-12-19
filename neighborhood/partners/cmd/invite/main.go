// Command invite renders the paired decisions from the held-out follow-up.
package main

import (
	"encoding/json"
	"fmt"
	"html/template"
	"os"
	"strconv"

	"github.com/WillBeebe/memoria/neighborhood/study"
)

func read(file string) []byte {
	x, err := os.ReadFile(file)
	if err != nil {
		panic(err)
	}
	return x
}

func number(x int) string {
	s := strconv.Itoa(x)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

func main() {
	var panels []study.InvitationStudy
	if err := json.Unmarshal(read("neighborhood/partners/results/confirmation.json"), &panels); err != nil {
		panic(err)
	}
	names := map[string]string{"solo": "Solo", "always": "Always consult", "cached": "Reuse the order", "alternating": "Alternate", "score": "Return score", "learned": "First reply", "confirmed": "Full confidence", "interrupted": "Short interruptions", "sustained": "Sustained changes"}
	funcs := template.FuncMap{
		"n": number, "name": func(s string) string { return names[s] },
		"bar": func(n, total int) template.CSS {
			return template.CSS(fmt.Sprintf("width:%.4f%%", 100*float64(n)/float64(total)))
		},
		"sum": func(a, b int) int { return a + b },
	}
	t := template.Must(template.New("page.html").Funcs(funcs).ParseFiles("neighborhood/partners/cmd/invite/page.html"))
	v := struct {
		CSS    template.CSS
		Panels []study.InvitationStudy
	}{template.CSS(read("build/partners/invite.css")), panels}
	if err := t.Execute(os.Stdout, v); err != nil {
		panic(err)
	}
}
