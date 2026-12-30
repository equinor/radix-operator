package utils

import (
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	meta "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// EnvironmentBuilder Handles construction of RE
type EnvironmentBuilder interface {
	WithEnvironmentName(string) EnvironmentBuilder
	WithAppName(string) EnvironmentBuilder
	WithAppLabel() EnvironmentBuilder
	WithOwner(owner meta.OwnerReference) EnvironmentBuilder
	WithRegistrationOwner(registration *radixv1.RadixRegistration) EnvironmentBuilder
	WithRegistrationBuilder(builder RegistrationBuilder) EnvironmentBuilder
	WithOrphaned(isOrphan bool) EnvironmentBuilder
	BuildRE() *radixv1.RadixEnvironment
}

// EnvironmentBuilderStruct Holds instance variables
type EnvironmentBuilderStruct struct {
	registrationBuilder RegistrationBuilder
	EnvironmentName     string
	AppName             string
	AppLabel            bool
	Owners              []meta.OwnerReference
	IsOrphan            bool
}

// WithEnvironmentName sets name of the environment
func (eb *EnvironmentBuilderStruct) WithEnvironmentName(name string) EnvironmentBuilder {
	eb.EnvironmentName = name
	return eb
}

// WithAppName sets application name
func (eb *EnvironmentBuilderStruct) WithAppName(appName string) EnvironmentBuilder {
	eb.AppName = appName
	return eb
}

// WithAppLabel appends "[radix-app]=$AppName" label
func (eb *EnvironmentBuilderStruct) WithAppLabel() EnvironmentBuilder {
	eb.AppLabel = true
	return eb
}

// WithOwner appends OwnerReference
func (eb *EnvironmentBuilderStruct) WithOwner(owner meta.OwnerReference) EnvironmentBuilder {
	eb.Owners = append(eb.Owners, owner)
	return eb
}

// WithRegistrationOwner appends new OwnerReference to a RadixRegistration
func (eb *EnvironmentBuilderStruct) WithRegistrationOwner(registration *radixv1.RadixRegistration) EnvironmentBuilder {
	if registration == nil {
		return eb
	}
	trueVar := true
	return eb.WithOwner(meta.OwnerReference{
		APIVersion: radixv1.SchemeGroupVersion.Identifier(),
		Kind:       radixv1.KindRadixRegistration,
		Name:       registration.Name,
		UID:        registration.UID,
		Controller: &trueVar,
	})
}

// WithRegistrationBuilder builds a RadixRegistration and appends new OwnerReference
func (eb *EnvironmentBuilderStruct) WithRegistrationBuilder(builder RegistrationBuilder) EnvironmentBuilder {
	eb.registrationBuilder = builder
	return eb
}

// WithOrphaned sets the Orphaned status flag
func (eb *EnvironmentBuilderStruct) WithOrphaned(isOrphan bool) EnvironmentBuilder {
	eb.IsOrphan = isOrphan
	return eb
}

// BuildRE builds RE structure based on set variables
func (eb *EnvironmentBuilderStruct) BuildRE() *radixv1.RadixEnvironment {

	var uniqueName string
	if eb.AppName == "" {
		uniqueName = eb.EnvironmentName
	} else if eb.EnvironmentName == "" {
		uniqueName = eb.AppName
	} else {
		uniqueName = GetEnvironmentNamespace(eb.AppName, eb.EnvironmentName)
	}

	if eb.registrationBuilder != nil {
		eb.WithRegistrationOwner(eb.registrationBuilder.BuildRR())
	}

	radixEnvironment := &radixv1.RadixEnvironment{
		APIVersion:      radixv1.SchemeGroupVersion.Identifier(),
		Kind:            radixv1.KindRadixEnvironment,
		Name:            uniqueName,
		Labels:          map[string]string{},
		OwnerReferences: eb.Owners,
		Spec: radixv1.RadixEnvironmentSpec{
			AppName: eb.AppName,
			EnvName: eb.EnvironmentName,
		},
		Status: radixv1.RadixEnvironmentStatus{
			Orphaned: eb.IsOrphan,
		},
	}

	if eb.AppLabel {
		radixEnvironment.ObjectMeta.Labels["radix-app"] = eb.AppName
	}

	return radixEnvironment
}

// NewEnvironmentBuilder constructor for environment builder
func NewEnvironmentBuilder() EnvironmentBuilder {

	return &EnvironmentBuilderStruct{
		Owners:   make([]meta.OwnerReference, 0),
		AppLabel: false,
		IsOrphan: false,
	}
}
