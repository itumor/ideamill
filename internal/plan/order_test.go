package plan

import (
	"reflect"
	"strings"
	"testing"
)

func TestOrder(t *testing.T) {
	tests := []struct {
		name    string
		tickets []Ticket
		want    [][]string
		wantErr []string // parts of the error
	}{
		{name: "no tickets"},
		{
			name: "waves in plan order",
			tickets: []Ticket{
				{Key: "page", After: []string{"api", "style"}},
				{Key: "style"},
				{Key: "api", After: []string{"store"}},
				{Key: "store"},
				{Key: "docs", After: []string{"style"}},
			},
			want: [][]string{{"style", "store"}, {"api", "docs"}, {"page"}},
		},
		{
			name: "circle",
			tickets: []Ticket{
				{Key: "free"},
				{Key: "a", After: []string{"b"}},
				{Key: "b", After: []string{"a", "free"}},
			},
			wantErr: []string{"circle: a, b"},
		},
		{name: "waits for itself", tickets: []Ticket{{Key: "a", After: []string{"a"}}}, wantErr: []string{"a waits for itself"}},
		{name: "unknown key", tickets: []Ticket{{Key: "a", After: []string{"x"}}}, wantErr: []string{`"a"`, `"x"`}},
		{name: "key used twice", tickets: []Ticket{{Key: "a"}, {Key: "a"}}, wantErr: []string{`"a" is used twice`}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			for range 20 {
				waves, err := Order(Plan{Tickets: tt.tickets})
				if tt.wantErr != nil {
					if err == nil {
						t.Fatalf("got waves %v, want an error", waves)
					}
					for _, part := range tt.wantErr {
						if !strings.Contains(err.Error(), part) {
							t.Fatalf("error %q does not contain %q", err, part)
						}
					}
					continue
				}
				if err != nil {
					t.Fatal(err)
				}
				var got [][]string
				for _, wave := range waves {
					var keys []string
					for _, ticket := range wave {
						keys = append(keys, ticket.Key)
					}
					got = append(got, keys)
				}
				if !reflect.DeepEqual(got, tt.want) {
					t.Fatalf("got %v, want %v", got, tt.want)
				}
			}
		})
	}
}
