package genericvalidator

import (
	"context"

	"k8s.io/apimachinery/pkg/runtime"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

type Validator[TObj runtime.Object] interface {
	Validate(ctx context.Context, obj TObj) (warnings admission.Warnings, err error)
}

// UpdateValidator can be implemented by an update Validator that needs the existing object,
// for example to enforce immutable fields. When implemented, ValidateUpdate is called instead of Validate.
type UpdateValidator[TObj runtime.Object] interface {
	ValidateUpdate(ctx context.Context, oldObj, newObj TObj) (warnings admission.Warnings, err error)
}

// ValidatorFunc is a function type that implements the Validator interface.
// It can be used to create inline validators without needing to define a separate struct.
type ValidatorFunc[TObj runtime.Object] func(ctx context.Context, obj TObj) (warnings admission.Warnings, err error)

func (f ValidatorFunc[TObj]) Validate(ctx context.Context, obj TObj) (warnings admission.Warnings, err error) {
	return f(ctx, obj)
}
