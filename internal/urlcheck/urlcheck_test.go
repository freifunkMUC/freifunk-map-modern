package urlcheck

import "testing"

func TestNonPublicAddressesAreRefused(t *testing.T) {
	for _, addr := range []string{
		"127.0.0.1", "10.0.0.1", "192.168.1.1", "169.254.169.254", "100.64.0.1", "100.100.100.100",
		"0.1.2.3", "198.18.0.1", "255.255.255.255", "224.0.0.1",
		"[::1]", "[fd00::1]", "[fe80::1%25eth0]", "[::ffff:10.0.0.1]", "[64:ff9b::a00:1]", "[2002:a00:1::1]",
	} {
		if IsSafeURL("http://" + addr + "/") {
			t.Errorf("IsSafeURL accepts %s", addr)
		}
	}
	for _, addr := range []string{"93.184.215.14", "[2606:4700::1111]", "[64:ff9b::5db8:d70e]"} {
		if !IsSafeURL("https://" + addr + "/") {
			t.Errorf("IsSafeURL refuses %s", addr)
		}
	}
}

func TestDialControl(t *testing.T) {
	for _, a := range []string{"127.0.0.1:80", "100.64.0.1:443", "[fe80::1%eth0]:80", "nonsense"} {
		if DialControl("tcp", a, nil) == nil {
			t.Errorf("DialControl allows %s", a)
		}
	}
	if err := DialControl("tcp", "93.184.215.14:443", nil); err != nil {
		t.Error(err)
	}
}
