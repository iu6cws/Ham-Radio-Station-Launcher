package rete

import "testing"

func TestComandoPtt(t *testing.T) {
	for r, v := range map[string][2]bool{"T 1\n": {true, true}, "T VFOA 1\n": {true, true}, "+\\set_ptt 3\n": {true, true},
		"T 0\n": {false, true}, "\\set_ptt 0\n": {false, true}, "t\n": {}, "F 14074000\n": {}, "M USB 2700\n": {}, "T\n": {}} {
		a, b := ComandoPtt(r)
		if a != v[0] || b != v[1] {
			t.Fatalf("%q: %v %v", r, a, b)
		}
	}
}

func TestFirma(t *testing.T) {
	r := Richiesta{Tipo: "audio", Radio: "r2", Sessione: "s"}
	r.Firma = Firma("123456", "n", r)
	if !FirmaGiusta("123456", "n", r) || FirmaGiusta("123457", "n", r) || FirmaGiusta("123456", "m", r) {
		t.Fatal("firma")
	}
	r.Tipo = "cat"
	if FirmaGiusta("123456", "n", r) {
		t.Fatal("la firma non copre il tipo")
	}
}
