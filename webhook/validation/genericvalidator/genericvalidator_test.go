package genericvalidator_test

import (
	"context"
	"errors"
	"testing"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/webhook/validation/genericvalidator"
	"github.com/stretchr/testify/assert"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

func TestNewGenericValidator(t *testing.T) {
	validatorFn := genericvalidator.ValidatorFunc[*v1.RadixRegistration](func(ctx context.Context, obj *v1.RadixRegistration) (admission.Warnings, error) {
		return admission.Warnings{"some warnings"}, errors.New("some error")
	})

	genVal := genericvalidator.NewGenericAdmissionValidator(validatorFn, nil, nil)

	ctx := admission.NewContextWithRequest(t.Context(), admission.Request{})
	actualWarnings, err := genVal.ValidateCreate(ctx, &v1.RadixRegistration{})
	expectedWarnings := admission.Warnings{"some warnings"}

	assert.Equal(t, expectedWarnings, actualWarnings)
	assert.EqualError(t, err, "some error")
}

type updateValidatorStub struct {
	validateCalled bool
	oldName        string
	newName        string
}

func (s *updateValidatorStub) Validate(context.Context, *v1.RadixEnvironment) (admission.Warnings, error) {
	s.validateCalled = true
	return nil, nil
}

func (s *updateValidatorStub) ValidateUpdate(_ context.Context, oldObj, newObj *v1.RadixEnvironment) (admission.Warnings, error) {
	s.oldName, s.newName = oldObj.Name, newObj.Name
	return admission.Warnings{"update warning"}, errors.New("update error")
}

func TestValidateUpdate_UsesUpdateValidatorWhenImplemented(t *testing.T) {
	stub := &updateValidatorStub{}
	genVal := genericvalidator.NewGenericAdmissionValidator(nil, stub, nil)

	ctx := admission.NewContextWithRequest(t.Context(), admission.Request{})
	warnings, err := genVal.ValidateUpdate(ctx, &v1.RadixEnvironment{Name: "old"}, &v1.RadixEnvironment{Name: "new"})

	assert.Equal(t, admission.Warnings{"update warning"}, warnings)
	assert.EqualError(t, err, "update error")
	assert.Equal(t, "old", stub.oldName)
	assert.Equal(t, "new", stub.newName)
	assert.False(t, stub.validateCalled, "Validate must not be called when ValidateUpdate is implemented")
}

func TestValidateUpdate_FallsBackToValidate(t *testing.T) {
	var validated *v1.RadixEnvironment
	validatorFn := genericvalidator.ValidatorFunc[*v1.RadixEnvironment](func(_ context.Context, obj *v1.RadixEnvironment) (admission.Warnings, error) {
		validated = obj
		return nil, nil
	})
	genVal := genericvalidator.NewGenericAdmissionValidator(nil, validatorFn, nil)

	ctx := admission.NewContextWithRequest(t.Context(), admission.Request{})
	_, err := genVal.ValidateUpdate(ctx, &v1.RadixEnvironment{Name: "old"}, &v1.RadixEnvironment{Name: "new"})

	assert.NoError(t, err)
	assert.Equal(t, "new", validated.Name)
}
