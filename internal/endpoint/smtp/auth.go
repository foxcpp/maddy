package smtp

import (
	"crypto/tls"

	"github.com/emersion/go-sasl"
	"github.com/foxcpp/maddy/internal/auth"
)

func (s *Session) AuthMechanisms() []string {
	return s.endp.saslAuth.SASLMechanisms()
}

func (s *Session) Auth(mech string) (sasl.Server, error) {
	var tlsState *tls.ConnectionState
	if s.connState.TLS.HandshakeComplete {
		tlsState = &s.connState.TLS
	}

	return &authSASLServer{
		Server: s.endp.saslAuth.CreateSASL(mech, &auth.SASLContext{
			Service:    "SMTP",
			LocalAddr:  s.connState.LocalAddr,
			RemoteAddr: s.connState.RemoteAddr,
			TLS:        tlsState,
		}, func(identity string, data auth.ContextData) error {
			s.connState.AuthUser = identity
			s.connState.AuthPassword = data.Password
			return nil
		}),
		endp: s.endp,
	}, nil
}

// authSASLServer counts AUTH failures reported by the wrapped sasl.Server.
type authSASLServer struct {
	sasl.Server
	endp *Endpoint
}

func (s *authSASLServer) Next(response []byte) (challenge []byte, done bool, err error) {
	challenge, done, err = s.Server.Next(response)
	if err != nil {
		failedLogins.WithLabelValues(s.endp.name).Inc()
	}
	return
}
