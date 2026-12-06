package expr

import "testing"

func TestEval(t *testing.T) {
	env := &Env{
		Vars: map[string]Value{"$FIELDVALUE": "CM07", "VALUE": 1234.0, "QRB": 450.0, "$FIELDVALUE.Mult1": 3.0},
		Funcs: map[string]Func{"Helpers.PadNumber3": func(a []Value) (Value, error) {
			return callMethod(a[0], "PadLeft", []Value{3.0, "0"})
		}},
	}
	cases := map[string]string{
		`$FIELDVALUE.Substring(0,2)+$FIELDVALUE.Substring(2).TrimStart('0')`: "CM7",
		`"CM"+$FIELDVALUE.Substring(2).TrimStart('0')`:                       "CM7",
		`$FIELDVALUE.PadLeft(6,'0')`:                                         "00CM07",
		`Helpers.PadNumber3("7")`:                                            "007",
		`VALUE+Floor(VALUE/500)*0.1`:                                         "1234.2",
		`QRB>=100&&QRB<=800`:                                                 "True",
		`If($FIELDVALUE.Mult1<>0,1000000000,0)`:                              "1000000000",
		`$FIELDVALUE.Replace("CM","X").Length`:                               "3",
		`$FIELDVALUE.Substring(9)`:                                           "",
	}
	for src, want := range cases {
		e, err := Compile(src)
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		got, err := e.EvalString(env)
		if err != nil || got != want {
			t.Errorf("%s = %q (%v), want %q", src, got, err, want)
		}
	}
}
