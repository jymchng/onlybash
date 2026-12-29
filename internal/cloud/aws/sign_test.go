package aws

import (
	"bufio"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"strings"
	"testing"
	"time"
)

// AWS's published test vectors for Signature Version 4: the text to sign, the
// hash of it and the signature are compared, each with AWS's.
func TestSignPublishedVectors(t *testing.T) {
	data, err := os.ReadFile("testdata/sigv4.json")
	if err != nil {
		t.Fatal(err)
	}
	var file struct {
		Vectors []struct {
			Name    string
			Context struct {
				Credentials struct {
					ID     string `json:"access_key_id"`
					Secret string `json:"secret_access_key"`
					Token  string
				}
				Normalize        bool
				SignBody         bool `json:"sign_body"`
				OmitSessionToken bool `json:"omit_session_token"`
				Region, Service  string
				Timestamp        time.Time
			}
			Request, Canonical, ToSign, Signature string
		}
	}
	if err := json.Unmarshal(data, &file); err != nil {
		t.Fatal(err)
	}
	checked := 0
	for _, v := range file.Vectors {
		if !v.Context.Normalize {
			continue // only S3 leaves "//" and ".." as they are
		}
		t.Run(v.Name, func(t *testing.T) {
			c := v.Context
			// Two vectors have a path that no client can send as it is: the
			// path's encoding is checked, and the rest is in the others.
			if _, rest, _ := strings.Cut(v.Request, " "); !strings.HasPrefix(rest, "http") {
				path, _, _ := strings.Cut(rest, " HTTP/1.1")
				path, _, _ = strings.Cut(path, "?")
				if u := (&url.URL{Path: path}).EscapedPath(); u != path && !strings.Contains(path, "%") {
					if got, want := canonicalPath(path), strings.Split(v.Canonical, "\n")[1]; got != want {
						t.Errorf("path %s, want %s", got, want)
					}
					return
				}
			}
			r, body := vectorRequest(t, v.Request)
			cred := Credentials{AccessKeyID: c.Credentials.ID, SecretAccessKey: c.Credentials.Secret, SessionToken: c.Credentials.Token}
			if c.OmitSessionToken {
				cred.SessionToken = "" // it is added behind the signature
			}
			if c.SignBody {
				r.Header.Set("X-Amz-Content-Sha256", digest(body))
			}
			Sign(r, body, cred, c.Region, c.Service, c.Timestamp)
			s := signing(r, body, c.Region, c.Service, c.Timestamp)
			if s.canonical != v.Canonical {
				t.Errorf("canonical request:\n%s\nwant:\n%s", s.canonical, v.Canonical)
			}
			if s.text != v.ToSign {
				t.Errorf("string to sign:\n%s\nwant:\n%s", s.text, v.ToSign)
			}
			if got := r.Header.Get("Authorization"); !strings.HasSuffix(got, "Signature="+v.Signature) {
				t.Errorf("got %s, want the signature %s", got, v.Signature)
			}
		})
		checked++
	}
	if checked < 30 {
		t.Fatalf("only %d vectors", checked)
	}
}

func vectorRequest(t *testing.T, text string) (*http.Request, []byte) {
	t.Helper()
	head, body, _ := strings.Cut(text, "\n\n")
	sc := bufio.NewScanner(strings.NewReader(head))
	sc.Scan()
	method, rest, _ := strings.Cut(sc.Text(), " ")
	path, query, _ := strings.Cut(strings.TrimSuffix(rest, " HTTP/1.1"), "?")
	r := &http.Request{Method: method, URL: &url.URL{Scheme: "https", Path: path, RawQuery: query}, Header: http.Header{}}
	last := ""
	for sc.Scan() {
		if line := sc.Text(); strings.HasPrefix(line, " ") { // a folded line
			vs := r.Header[last]
			vs[len(vs)-1] += " " + strings.TrimSpace(line)
			continue
		}
		name, value, _ := strings.Cut(sc.Text(), ":")
		if last = http.CanonicalHeaderKey(name); last == "Host" {
			r.Host = value
			continue
		}
		r.Header.Add(name, value)
	}
	return r, []byte(body)
}

// A model's ARN has characters that are encoded on the wire and once more in
// the text to sign.
func TestSignEncodesAnARNTwice(t *testing.T) {
	arn := "arn:aws:bedrock:us-east-1:123456789012:application-inference-profile/abc"
	r, _ := http.NewRequest(http.MethodPost, "https://bedrock-runtime.us-east-1.amazonaws.com/model/"+Escape(arn)+"/invoke", nil)
	if got := r.URL.EscapedPath(); got != "/model/arn%3Aaws%3Abedrock%3Aus-east-1%3A123456789012%3Aapplication-inference-profile%2Fabc/invoke" {
		t.Fatalf("on the wire: %s", got)
	}
	s := signing(r, nil, "us-east-1", "bedrock", time.Now())
	if !strings.HasPrefix(s.canonical, "POST\n/model/arn%253Aaws%253Abedrock%253Aus-east-1%253A123456789012%253Aapplication-inference-profile%252Fabc/invoke\n") {
		t.Fatal(s.canonical)
	}
}

func TestCredentialsAreNeverPrinted(t *testing.T) {
	c := Credentials{AccessKeyID: "AKIDEXAMPLE", SecretAccessKey: "wJalr/SECRET+x", SessionToken: "tok/EN==", Source: "profile dev"}
	j, _ := json.Marshal(map[string]any{"c": c, "p": &c})
	all := fmt.Sprintf("%v %+v %#v %s %q %d", c, c, c, c, &c, c) + string(j) + c.LogValue().String() +
		c.Hide("AKIDEXAMPLE wJalr/SECRET+x tok/EN== tok%2FEN%3D%3D")
	for _, s := range []string{"AKID", "wJalr", "SECRET", "tok/", "EN=", "EN%3D"} {
		if strings.Contains(all, s) {
			t.Errorf("%q is in %s", s, all)
		}
	}
	if !strings.Contains(all, "profile dev") {
		t.Error(all)
	}
}
