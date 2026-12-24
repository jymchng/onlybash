package netenv

import (
	"bytes"
	"crypto/aes"
	"crypto/cipher"
	"crypto/pbkdf2"
	"crypto/sha1"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/asn1"
	"encoding/pem"
	"errors"
	"hash"
	"os"

	"github.com/jymchng/onlybash/internal/errs"
)

// readCA is the certificates of a PEM file, and how many it holds that
// cannot be read.
func readCA(path string) (certs []*x509.Certificate, bad int, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, 0, errs.Errorf("%s: %s", path, reason(err))
	}
	for {
		var b *pem.Block
		if b, data = pem.Decode(data); b == nil {
			break
		}
		if b.Type != "CERTIFICATE" && b.Type != "TRUSTED CERTIFICATE" {
			continue
		}
		c, err := x509.ParseCertificate(b.Bytes)
		if err != nil {
			bad++
			continue
		}
		certs = append(certs, c)
	}
	if len(certs) == 0 {
		return nil, bad, errs.Errorf("%s holds no certificate in PEM form", path)
	}
	return certs, bad, nil
}

// clientCert reads the client certificate anew each time, so that replaced
// files count at the next connection.
func clientCert() (*tls.Certificate, error) {
	certName, certFile := first(certVars...)
	keyName, keyFile := first(keyVars...)
	switch {
	case certFile == "":
		return nil, &Error{What: keyName + " is set without a certificate", Do: "Set " + certVars[0] + " to its PEM file" + thenRestart}
	case keyFile == "":
		return nil, &Error{What: certName + " is set without a key", Do: "Set " + keyVars[0] + " to its PEM file" + thenRestart}
	}
	cert, err := os.ReadFile(certFile)
	if err != nil {
		return nil, &Error{What: "The client certificate " + certFile + " cannot be read (" + reason(err) + ")", Do: "Correct " + certName + thenRestart}
	}
	key, err := os.ReadFile(keyFile)
	if err != nil {
		return nil, &Error{What: "The client key " + keyFile + " cannot be read (" + reason(err) + ")", Do: "Correct " + keyName + thenRestart}
	}
	passName, pass := first(passVars...)
	if key, err = unlock(key, pass); err != nil {
		if passName == "" {
			passName = passVars[0]
		}
		return nil, &Error{What: "The client key " + keyFile + " cannot be unlocked (" + err.Error() + ")", Do: "Correct " + passName + thenRestart}
	}
	pair, err := tls.X509KeyPair(cert, key)
	if err != nil {
		return nil, &Error{What: "The client certificate " + certFile + " and the key " + keyFile + " cannot be used (" + root(err) + ")", Do: "Correct " + certName + " and " + keyName + thenRestart}
	}
	return &pair, nil
}

var errWrongPass = errors.New("wrong passphrase")

// locked reports a PEM key that needs a passphrase.
func locked(data []byte) bool {
	return bytes.Contains(data, []byte("BEGIN ENCRYPTED PRIVATE KEY")) || bytes.Contains(data, []byte("Proc-Type: 4,ENCRYPTED"))
}

// unlock is a PEM key without its passphrase; a key that has none is
// returned as it is.
func unlock(data []byte, pass string) ([]byte, error) {
	if !locked(data) {
		return data, nil
	}
	if pass == "" {
		return nil, errors.New("it needs a passphrase")
	}
	for rest := data; ; {
		var b *pem.Block
		if b, rest = pem.Decode(rest); b == nil {
			return nil, errors.New("it holds no key in PEM form")
		}
		switch {
		case b.Type == "ENCRYPTED PRIVATE KEY":
			der, err := decryptPKCS8(b.Bytes, pass)
			if err != nil {
				return nil, err
			}
			return pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), nil
		case x509.IsEncryptedPEMBlock(b): //nolint:staticcheck // old OpenSSL keys are still in use
			der, err := x509.DecryptPEMBlock(b, []byte(pass)) //nolint:staticcheck
			if err != nil {
				return nil, errWrongPass
			}
			return pem.EncodeToMemory(&pem.Block{Type: b.Type, Bytes: der}), nil
		}
	}
}

var (
	oidPBES2  = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 13}
	oidPBKDF2 = asn1.ObjectIdentifier{1, 2, 840, 113549, 1, 5, 12}

	kdfHash = map[string]func() hash.Hash{
		"":                    sha1.New, // the default when none is named
		"1.2.840.113549.2.7":  sha1.New,
		"1.2.840.113549.2.9":  sha256.New,
		"1.2.840.113549.2.10": sha512.New384,
		"1.2.840.113549.2.11": sha512.New,
	}
	aesKeyLen = map[string]int{
		"2.16.840.1.101.3.4.1.2":  16,
		"2.16.840.1.101.3.4.1.22": 24,
		"2.16.840.1.101.3.4.1.42": 32,
	}
)

// decryptPKCS8 opens the form OpenSSL writes (RFC 8018: PBES2 with PBKDF2 and
// AES-CBC), which the standard library does not read.
func decryptPKCS8(der []byte, pass string) ([]byte, error) {
	other := errors.New("its encryption is not supported; write it anew with: openssl pkcs8 -topk8 -v2 aes-256-cbc")
	var info struct {
		Alg  pkix.AlgorithmIdentifier
		Data []byte
	}
	var params struct{ KDF, Enc pkix.AlgorithmIdentifier }
	var kdf struct {
		Salt []byte
		Iter int
		Len  int                      `asn1:"optional"`
		PRF  pkix.AlgorithmIdentifier `asn1:"optional"`
	}
	var iv []byte
	if _, err := asn1.Unmarshal(der, &info); err != nil || !info.Alg.Algorithm.Equal(oidPBES2) {
		return nil, other
	}
	if _, err := asn1.Unmarshal(info.Alg.Parameters.FullBytes, &params); err != nil || !params.KDF.Algorithm.Equal(oidPBKDF2) {
		return nil, other
	}
	if _, err := asn1.Unmarshal(params.KDF.Parameters.FullBytes, &kdf); err != nil {
		return nil, other
	}
	h, n := kdfHash[kdf.PRF.Algorithm.String()], aesKeyLen[params.Enc.Algorithm.String()]
	if _, err := asn1.Unmarshal(params.Enc.Parameters.FullBytes, &iv); err != nil || h == nil || n == 0 || len(iv) != aes.BlockSize ||
		kdf.Iter < 1 || kdf.Iter > 10_000_000 || len(info.Data) == 0 || len(info.Data)%aes.BlockSize != 0 {
		return nil, other
	}
	key, err := pbkdf2.Key(h, pass, kdf.Salt, kdf.Iter, n)
	if err != nil {
		return nil, other
	}
	block, err := aes.NewCipher(key)
	if err != nil {
		return nil, other
	}
	out := make([]byte, len(info.Data))
	cipher.NewCBCDecrypter(block, iv).CryptBlocks(out, info.Data)
	pad := int(out[len(out)-1])
	if pad < 1 || pad > aes.BlockSize || !bytes.Equal(out[len(out)-pad:], bytes.Repeat([]byte{byte(pad)}, pad)) {
		return nil, errWrongPass
	}
	out = out[:len(out)-pad]
	if _, err := x509.ParsePKCS8PrivateKey(out); err != nil {
		return nil, errWrongPass
	}
	return out, nil
}
