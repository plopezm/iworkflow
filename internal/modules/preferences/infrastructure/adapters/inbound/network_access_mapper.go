package inbound

import (
	"iworkflow/internal/modules/preferences/domain/models"
	"iworkflow/internal/modules/preferences/infrastructure/adapters/inbound/dto"
)

// toNetworkAccessDTO maps the domain status to the card data: one access link and QR code per
// interface, and the token string only while it is in play.
func toNetworkAccessDTO(status models.NetworkAccessStatus) dto.NetworkAccessDTO {
	var token *string
	if status.Token != nil {
		value := status.Token.Value()
		token = &value
	}
	return dto.NewNetworkAccessDTO(status.Enabled, status.Active, status.LockedByEnv, status.Port).
		WithTokenState(status.RequireToken, status.TokenActive).
		WithConfiguredPort(status.ConfiguredPort).
		WithAddresses(status.BindAddress, status.ConfiguredAddress).
		WithTargets(toAccessTargets(status)).
		WithToken(token)
}

// toAccessTargets builds the link and QR of every interface. The links carry the token while it is
// in play, so a scanned code signs the phone in.
func toAccessTargets(status models.NetworkAccessStatus) []dto.AccessTargetDTO {
	targets := make([]dto.AccessTargetDTO, 0, len(status.Targets))
	for _, network := range status.Targets {
		url := accessURL(network.Address, status)
		target := dto.AccessTargetDTO{
			Interface: network.Name,
			Address:   network.Address,
			AccessURL: url,
		}
		if svg, ok := RenderQRSVG(url); ok {
			target.QRSVG = &svg
		}
		targets = append(targets, target)
	}
	return targets
}

// accessURL is the link of one interface: HTTPS on the TLS port, or plain HTTP only while TLS is switched off
// (IWF_TLS=off).
func accessURL(address string, status models.NetworkAccessStatus) string {
	if status.TLSPort != 0 {
		return BuildSchemeURL("https", address, status.TLSPort, status.Token)
	}
	return BuildAccessURL(address, status.Port, status.Token)
}
