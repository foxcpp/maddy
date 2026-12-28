package smtp

import (
	"github.com/emersion/go-sasl"
	"github.com/foxcpp/maddy/internal/auth"
)

func (s *Session) AuthMechanisms() []string {
	return s.endp.saslAuth.SASLMechanisms()
}

func (s *Session) Auth(mech string) (sasl.Server, error) {
	return &authSASLServer{
		Server: s.endp.saslAuth.CreateSASL(mech, s.connState.RemoteAddr, func(identity string, data auth.ContextData) error {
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
