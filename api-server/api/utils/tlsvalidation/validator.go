package tlsvalidation

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
)

var defaultValidator = validator{}

func DefaultValidator() Validator {
	return &defaultValidator
}

type validator struct{}

func (v *validator) ValidateX509Certificate(certBytes, keyBytes []byte, dnsName string) (valid bool, failedValidationMessages []string) {
	defer func() {
		valid = len(failedValidationMessages) == 0
	}()

	certblock, intermediatBytes := pem.Decode(certBytes)
	if certblock == nil || certblock.Type != "CERTIFICATE" {
		failedValidationMessages = append(failedValidationMessages, "x509: missing PEM block for certificate")
		return
	}

	cert, err := x509.ParseCertificate(certblock.Bytes)
	if err != nil {
		failedValidationMessages = append(failedValidationMessages, err.Error())
		return
	}

	_, err = tls.X509KeyPair(certBytes, keyBytes)
	if err != nil {
		failedValidationMessages = append(failedValidationMessages, err.Error())
	}

	intermediatePool := x509.NewCertPool()
	intermediatePool.AppendCertsFromPEM(intermediatBytes)
	_, err = cert.Verify(x509.VerifyOptions{DNSName: dnsName, Intermediates: intermediatePool})
	if err != nil {
		failedValidationMessages = append(failedValidationMessages, err.Error())
	}

	return
}
