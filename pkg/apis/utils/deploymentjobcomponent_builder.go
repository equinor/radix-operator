package utils

import (
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
)

// DeployJobComponentBuilder Handles construction of RD job component
type DeployJobComponentBuilder interface {
	WithName(string) DeployJobComponentBuilder
	WithImage(string) DeployJobComponentBuilder
	WithPorts([]v1.ComponentPort) DeployJobComponentBuilder
	WithEnvironmentVariable(string, string) DeployJobComponentBuilder
	WithEnvironmentVariables(map[string]string) DeployJobComponentBuilder
	WithMonitoring(bool) DeployJobComponentBuilder
	WithAlwaysPullImageOnDeploy(bool) DeployJobComponentBuilder
	WithResource(map[string]string, map[string]string) DeployJobComponentBuilder
	WithVolumeMounts(...v1.RadixVolumeMount) DeployJobComponentBuilder
	WithSecrets([]string) DeployJobComponentBuilder
	WithSecretRefs(v1.RadixSecretRefs) DeployJobComponentBuilder
	WithSchedulerPort(*int32) DeployJobComponentBuilder
	WithPayloadPath(*string) DeployJobComponentBuilder
	WithTimeLimitSeconds(*int64) DeployJobComponentBuilder
	WithIdentity(*v1.Identity) DeployJobComponentBuilder
	WithRuntime(*v1.Runtime) DeployJobComponentBuilder
	WithBatchStatusRules(batchStatusRules ...v1.BatchStatusRule) DeployJobComponentBuilder
	BuildJobComponent() v1.RadixDeployJobComponent
}

type deployJobComponentBuilder struct {
	name                    string
	image                   string
	ports                   []v1.ComponentPort
	environmentVariables    map[string]string
	monitoring              bool
	alwaysPullImageOnDeploy bool
	secrets                 []string
	secretRefs              v1.RadixSecretRefs
	resources               v1.ResourceRequirements
	volumeMounts            []v1.RadixVolumeMount
	schedulerPort           *int32
	payloadPath             *string
	timeLimitSeconds        *int64
	identity                *v1.Identity
	runtime                 *v1.Runtime
	batchStatusRules        []v1.BatchStatusRule
}

func (dcb *deployJobComponentBuilder) WithVolumeMounts(volumeMounts ...v1.RadixVolumeMount) DeployJobComponentBuilder {
	dcb.volumeMounts = volumeMounts
	return dcb
}

func (dcb *deployJobComponentBuilder) WithResource(request map[string]string, limit map[string]string) DeployJobComponentBuilder {
	dcb.resources = v1.ResourceRequirements{
		Limits:   limit,
		Requests: request,
	}
	return dcb
}

func (dcb *deployJobComponentBuilder) WithName(name string) DeployJobComponentBuilder {
	dcb.name = name
	return dcb
}

func (dcb *deployJobComponentBuilder) WithImage(image string) DeployJobComponentBuilder {
	dcb.image = image
	return dcb
}

func (dcb *deployJobComponentBuilder) WithPorts(ports []v1.ComponentPort) DeployJobComponentBuilder {
	if dcb.ports == nil {
		dcb.ports = make([]v1.ComponentPort, 0)
	}
	for i := range ports {
		dcb.ports = append(dcb.ports, v1.ComponentPort{Name: ports[i].Name, Port: ports[i].Port})
	}
	return dcb
}

func (dcb *deployJobComponentBuilder) WithMonitoring(monitoring bool) DeployJobComponentBuilder {
	dcb.monitoring = monitoring
	return dcb
}

func (dcb *deployJobComponentBuilder) WithAlwaysPullImageOnDeploy(val bool) DeployJobComponentBuilder {
	dcb.alwaysPullImageOnDeploy = val
	return dcb
}

func (dcb *deployJobComponentBuilder) WithEnvironmentVariable(name string, value string) DeployJobComponentBuilder {
	if dcb.environmentVariables == nil {
		dcb.environmentVariables = make(map[string]string)
	}

	dcb.environmentVariables[name] = value
	return dcb
}

func (dcb *deployJobComponentBuilder) WithEnvironmentVariables(environmentVariables map[string]string) DeployJobComponentBuilder {
	dcb.environmentVariables = environmentVariables
	return dcb
}

func (dcb *deployJobComponentBuilder) WithSecrets(secrets []string) DeployJobComponentBuilder {
	dcb.secrets = secrets
	return dcb
}

func (dcb *deployJobComponentBuilder) WithSecretRefs(secretRefs v1.RadixSecretRefs) DeployJobComponentBuilder {
	dcb.secretRefs = secretRefs
	return dcb
}

func (dcb *deployJobComponentBuilder) WithSchedulerPort(port *int32) DeployJobComponentBuilder {
	dcb.schedulerPort = port
	return dcb
}

func (dcb *deployJobComponentBuilder) WithPayloadPath(path *string) DeployJobComponentBuilder {
	dcb.payloadPath = path
	return dcb
}

func (dcb *deployJobComponentBuilder) WithTimeLimitSeconds(timeLimitSeconds *int64) DeployJobComponentBuilder {
	dcb.timeLimitSeconds = timeLimitSeconds
	return dcb
}

func (dcb *deployJobComponentBuilder) WithIdentity(identity *v1.Identity) DeployJobComponentBuilder {
	dcb.identity = identity
	return dcb
}

func (dcb *deployJobComponentBuilder) WithRuntime(runtime *v1.Runtime) DeployJobComponentBuilder {
	dcb.runtime = runtime
	return dcb
}

func (dcb *deployJobComponentBuilder) WithBatchStatusRules(batchStatusRules ...v1.BatchStatusRule) DeployJobComponentBuilder {
	dcb.batchStatusRules = batchStatusRules
	return dcb
}

func (dcb *deployJobComponentBuilder) BuildJobComponent() v1.RadixDeployJobComponent {
	var payload *v1.RadixJobComponentPayload
	if dcb.payloadPath != nil {
		payload = &v1.RadixJobComponentPayload{Path: *dcb.payloadPath}
	}

	return v1.RadixDeployJobComponent{
		Image:                   dcb.image,
		Name:                    dcb.name,
		Ports:                   dcb.ports,
		Monitoring:              dcb.monitoring,
		Secrets:                 dcb.secrets,
		SecretRefs:              dcb.secretRefs,
		EnvironmentVariables:    dcb.environmentVariables,
		Resources:               dcb.resources,
		VolumeMounts:            dcb.volumeMounts,
		SchedulerPort:           dcb.schedulerPort,
		Payload:                 payload,
		AlwaysPullImageOnDeploy: dcb.alwaysPullImageOnDeploy,
		TimeLimitSeconds:        dcb.timeLimitSeconds,
		Identity:                dcb.identity,
		Runtime:                 dcb.runtime,
		BatchStatusRules:        dcb.batchStatusRules,
	}
}

// NewDeployJobComponentBuilder Constructor for jop component builder
func NewDeployJobComponentBuilder() DeployJobComponentBuilder {
	return &deployJobComponentBuilder{}
}
