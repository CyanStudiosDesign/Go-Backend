package projectauth

import "testing"

func TestPasswordPolicyAndRedirects(t *testing.T) {
	p := PasswordPolicy{MinLength: 10, MaxLength: 72, Uppercase: true, Digit: true, Symbol: true}
	if p.Check("weakpassword") == nil || p.Check("Strong123!") != nil {
		t.Fatal("password policy failed")
	}
	for _, u := range []string{"https://app.example.com/callback", "http://localhost:3000/auth"} {
		if !validRedirect(u) {
			t.Fatal(u)
		}
	}
	for _, u := range []string{"https://*.example.com", "https://app.example.com/#token", "http://example.com", "https://user:secret@example.com", "javascript:alert(1)"} {
		if validRedirect(u) {
			t.Fatal("accepted", u)
		}
	}
}
