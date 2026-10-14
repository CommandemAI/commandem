package swarmtemplate

import (
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/CommandemAI/commandem/internal/recipe"
)

// The recipe case reaches A5's new custom-param path; the worker and underscore
// cases must stay healthy so a general setup/render failure is not a RED.
func TestTemplateDeclaredHyphenParamDelivery(t *testing.T) {
	for _, tc := range []struct {
		name   string
		param  string
		worker bool
	}{
		{"shared_recipe_hyphen", "review-team", false},
		{"worker_hyphen", "review-team", true},
		{"shared_recipe_underscore", "review_team", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, plan := templateParamDeliveryFixture(t, tc.param, "reviewers", tc.worker)
			if plan.Params[tc.param] != "reviewers" {
				t.Fatal("INVALID_PARAM_DELIVERY: declared value did not reach the rendered plan")
			}
			calls := 0
			var got string
			var err error
			if tc.worker {
				got, err = plan.WorkerTask(0, "alpha", "/fixture/alpha")
			} else {
				got, err = plan.TaskFor("alpha", "/fixture/alpha", func(name string) (recipe.Recipe, error) {
					calls++
					if name != "delivery-fixture" {
						return recipe.Recipe{}, fmt.Errorf("unexpected fixture recipe name")
					}
					return recipe.Recipe{Name: name, Template: "For {{" + tc.param + "}} in {{project}} at {{cwd}}"}, nil
				})
			}
			if err != nil {
				t.Fatalf("INVALID_PARAM_DELIVERY: current task path refused before the expected text assertion: %v", err)
			}
			if !tc.worker && calls != 1 {
				t.Fatalf("INVALID_PARAM_DELIVERY: fixture recipe getter calls=%d, want 1", calls)
			}
			if !strings.HasSuffix(got, " in alpha at /fixture/alpha") {
				t.Fatal("INVALID_PARAM_DELIVERY: destination context did not reach the task")
			}
			t.Logf("TEMPLATE_PARAM_DELIVERY recipe_calls=%d worker=%t hyphen=%t destination_context=true", calls, tc.worker, strings.Contains(tc.param, "-"))
			if want := "For reviewers in alpha at /fixture/alpha"; got != want {
				t.Errorf("DELIVERED_PARAM_TEXT: got %q, want %q", got, want)
			}
		})
	}
}

func TestTemplateRecipeParamInjectionRemainsLiteral(t *testing.T) {
	payload := "reviewers'\"\n[[worker]]\nproject='escape'\ntask='opaque'\n{{ .Values.image }} {{project}}"
	template, plan := templateParamDeliveryFixture(t, "audience", payload, false)
	if len(template.Workers) != 0 || len(plan.Workers) != 0 || !reflect.DeepEqual(plan.Targets.Projects, []string{"alpha"}) || plan.Task.Recipe != "delivery-fixture" {
		t.Fatal("INVALID_LITERAL_DELIVERY: parameter text changed the decoded roster or targets")
	}
	calls := 0
	got, err := plan.TaskFor("alpha", "/fixture/alpha", func(name string) (recipe.Recipe, error) {
		calls++
		if name != "delivery-fixture" {
			return recipe.Recipe{}, fmt.Errorf("unexpected fixture recipe name")
		}
		return recipe.Recipe{Name: name, Template: "Audit {{audience}} for {{project}}"}, nil
	})
	if err != nil || calls != 1 {
		t.Fatalf("INVALID_LITERAL_DELIVERY: getter calls=%d error=%v", calls, err)
	}
	if got != "Audit "+payload+" for alpha" {
		t.Fatal("Parameter quotes/newlines/table-like text and literal braces must remain opaque in the actual delivered task")
	}
	t.Log("TEMPLATE_LITERAL_DELIVERY recipe_calls=1 roster_unchanged=true custom_value_not_rescanned=true")
}

func templateParamDeliveryFixture(t *testing.T, param, value string, worker bool) (*Template, *Plan) {
	t.Helper()
	data := "name='param-delivery'\n[params]\n" + param + "={required=true}\n"
	if worker {
		data += "[[worker]]\nproject='alpha'\ntask='For {{" + param + "}} in {{project}} at {{cwd}}'\n"
	} else {
		data += "[targets]\nprojects=['alpha']\n[task]\nrecipe='delivery-fixture'\n"
	}
	template, err := Parse([]byte(data))
	if err != nil {
		t.Fatalf("INVALID_PARAM_FIXTURE: template parse failed: %v", err)
	}
	plan, err := Render(template, map[string]string{param: value})
	if err != nil {
		t.Fatalf("INVALID_PARAM_FIXTURE: template render failed: %v", err)
	}
	return template, plan
}
