package services_test

import (
	"errors"
	"testing"

	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/app/services"
	"github.com/PapilioVPN/price-api/internal/modules/sources/providers/domain"
)

func TestInvalidCredentialInputsStopBeforeStorage(t *testing.T) {
	service := services.Credentials{}
	for _, operation := range []func() error{
		func() error { _, err := service.Get(t.Context(), 0); return err },
		func() error { _, err := service.Set(t.Context(), 0, nil); return err },
		func() error { _, err := service.Set(t.Context(), 1, map[string]string{" ": "value"}); return err },
		func() error {
			_, err := (services.CredentialCollection{}).GetByProviderIDs(t.Context(), []int64{1, -1})
			return err
		},
	} {
		if err := operation(); !errors.Is(err, domain.ErrInvalidInput) {
			t.Fatalf("invalid credential input reached storage: %v", err)
		}
	}
}
