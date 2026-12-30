package utils

import (
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
)

// DeployComponentBuilder Handles construction of RD component
type DeployComponentBuilder interface {
	WithName(string) DeployComponentBuilder
	WithImage(string) DeployComponentBuilder
	WithPort(string, int32) DeployComponentBuilder
	WithPorts([]v1.ComponentPort) DeployComponentBuilder
	WithEnvironmentVariable(string, string) DeployComponentBuilder
	WithEnvironmentVariables(map[string]string) DeployComponentBuilder
	WithPublicPort(string) DeployComponentBuilder
	WithMonitoring(bool) DeployComponentBuilder
	WithMonitoringConfig(v1.MonitoringConfig) DeployComponentBuilder
	WithAlwaysPullImageOnDeploy(bool) DeployComponentBuilder
	WithReplicas(*int) DeployComponentBuilder
	WithReplicasOverride(*int) DeployComponentBuilder
	WithResource(map[string]string, map[string]string) DeployComponentBuilder
	WithVolumeMounts(...v1.RadixVolumeMount) DeployComponentBuilder
	WithSecrets([]string) DeployComponentBuilder
	WithSecretRefs(v1.RadixSecretRefs) DeployComponentBuilder
	WithDNSAppAlias(bool) DeployComponentBuilder
	WithExternalDNS(...v1.RadixDeployExternalDNS) DeployComponentBuilder
	WithHorizontalScaling(scaling *v1.RadixHorizontalScaling) DeployComponentBuilder
	WithAuthentication(*v1.Authentication) DeployComponentBuilder
	WithIdentity(*v1.Identity) DeployComponentBuilder
	WithRuntime(*v1.Runtime) DeployComponentBuilder
	WithRunAsUser(*int64) DeployComponentBuilder
	BuildComponent() v1.RadixDeployComponent
}

type deployComponentBuilder struct {
	name                    string
	image                   string
	ports                   []v1.ComponentPort
	environmentVariables    map[string]string
	publicPort              string
	monitoring              bool
	monitoringConfig        v1.MonitoringConfig
	replicas                *int
	replicasOverride        *int
	alwaysPullImageOnDeploy bool
	secrets                 []string
	secretRefs              v1.RadixSecretRefs
	dnsAppAlias             bool
	externalDNS             []v1.RadixDeployExternalDNS
	resources               v1.ResourceRequirements
	horizontalScaling       *v1.RadixHorizontalScaling
	volumeMounts            []v1.RadixVolumeMount
	authentication          *v1.Authentication
	identity                *v1.Identity
	runtime                 *v1.Runtime
	runAsUser               *int64
}

func (dcb *deployComponentBuilder) WithVolumeMounts(volumeMounts ...v1.RadixVolumeMount) DeployComponentBuilder {
	dcb.volumeMounts = volumeMounts
	return dcb
}

func (dcb *deployComponentBuilder) WithResource(request map[string]string, limit map[string]string) DeployComponentBuilder {
	dcb.resources = v1.ResourceRequirements{
		Limits:   limit,
		Requests: request,
	}
	return dcb
}

func (dcb *deployComponentBuilder) WithName(name string) DeployComponentBuilder {
	dcb.name = name
	return dcb
}

func (dcb *deployComponentBuilder) WithAlwaysPullImageOnDeploy(val bool) DeployComponentBuilder {
	dcb.alwaysPullImageOnDeploy = val
	return dcb
}

func (dcb *deployComponentBuilder) WithDNSAppAlias(createDNSAppAlias bool) DeployComponentBuilder {
	dcb.dnsAppAlias = createDNSAppAlias
	return dcb
}

func (dcb *deployComponentBuilder) WithExternalDNS(externalDNS ...v1.RadixDeployExternalDNS) DeployComponentBuilder {
	dcb.externalDNS = externalDNS
	return dcb
}

func (dcb *deployComponentBuilder) WithImage(image string) DeployComponentBuilder {
	dcb.image = image
	return dcb
}

func (dcb *deployComponentBuilder) WithPort(name string, port int32) DeployComponentBuilder {
	if dcb.ports == nil {
		dcb.ports = make([]v1.ComponentPort, 0)
	}

	dcb.ports = append(dcb.ports, v1.ComponentPort{Name: name, Port: port})
	return dcb
}

func (dcb *deployComponentBuilder) WithPorts(ports []v1.ComponentPort) DeployComponentBuilder {
	for i := range ports {
		dcb.WithPort(ports[i].Name, ports[i].Port)
	}
	return dcb
}

func (dcb *deployComponentBuilder) WithPublicPort(publicPort string) DeployComponentBuilder {
	dcb.publicPort = publicPort
	return dcb
}

func (dcb *deployComponentBuilder) WithMonitoring(monitoring bool) DeployComponentBuilder {
	dcb.monitoring = monitoring
	return dcb
}

func (dcb *deployComponentBuilder) WithMonitoringConfig(monitoringConfig v1.MonitoringConfig) DeployComponentBuilder {
	dcb.monitoringConfig = monitoringConfig
	return dcb
}

func (dcb *deployComponentBuilder) WithReplicas(replicas *int) DeployComponentBuilder {
	dcb.replicas = replicas
	return dcb
}
func (dcb *deployComponentBuilder) WithReplicasOverride(replicas *int) DeployComponentBuilder {
	dcb.replicasOverride = replicas
	return dcb
}

func (dcb *deployComponentBuilder) WithEnvironmentVariable(name string, value string) DeployComponentBuilder {
	if dcb.environmentVariables == nil {
		dcb.environmentVariables = make(map[string]string)
	}

	dcb.environmentVariables[name] = value
	return dcb
}

func (dcb *deployComponentBuilder) WithEnvironmentVariables(environmentVariables map[string]string) DeployComponentBuilder {
	dcb.environmentVariables = environmentVariables
	return dcb
}

func (dcb *deployComponentBuilder) WithSecrets(secrets []string) DeployComponentBuilder {
	dcb.secrets = secrets
	return dcb
}

func (dcb *deployComponentBuilder) WithSecretRefs(secretRefs v1.RadixSecretRefs) DeployComponentBuilder {
	dcb.secretRefs = secretRefs
	return dcb
}

func (dcb *deployComponentBuilder) WithHorizontalScaling(scaling *v1.RadixHorizontalScaling) DeployComponentBuilder {
	dcb.horizontalScaling = scaling
	return dcb
}

func (dcb *deployComponentBuilder) WithAuthentication(authentication *v1.Authentication) DeployComponentBuilder {
	dcb.authentication = authentication
	return dcb
}

func (dcb *deployComponentBuilder) WithIdentity(identity *v1.Identity) DeployComponentBuilder {
	dcb.identity = identity
	return dcb
}

func (dcb *deployComponentBuilder) WithRuntime(runtime *v1.Runtime) DeployComponentBuilder {
	dcb.runtime = runtime
	return dcb
}

func (dcb *deployComponentBuilder) WithRunAsUser(runAsUser *int64) DeployComponentBuilder {
	dcb.runAsUser = runAsUser
	return dcb
}

func (dcb *deployComponentBuilder) BuildComponent() v1.RadixDeployComponent {
	return v1.RadixDeployComponent{
		Image:                   dcb.image,
		Name:                    dcb.name,
		Ports:                   dcb.ports,
		PublicPort:              dcb.publicPort,
		Monitoring:              dcb.monitoring,
		MonitoringConfig:        dcb.monitoringConfig,
		Replicas:                dcb.replicas,
		ReplicasOverride:        dcb.replicasOverride,
		Secrets:                 dcb.secrets,
		SecretRefs:              dcb.secretRefs,
		EnvironmentVariables:    dcb.environmentVariables,
		DNSAppAlias:             dcb.dnsAppAlias,
		ExternalDNS:             dcb.externalDNS,
		Resources:               dcb.resources,
		HorizontalScaling:       dcb.horizontalScaling,
		VolumeMounts:            dcb.volumeMounts,
		AlwaysPullImageOnDeploy: dcb.alwaysPullImageOnDeploy,
		Authentication:          dcb.authentication,
		Identity:                dcb.identity,
		Runtime:                 dcb.runtime,
		RunAsUser:               dcb.runAsUser,
	}
}

// NewDeployComponentBuilder Constructor for component builder
func NewDeployComponentBuilder() DeployComponentBuilder {
	return &deployComponentBuilder{}
}
