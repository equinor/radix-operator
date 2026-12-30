package radixapplication

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/branch"
	"github.com/equinor/radix-operator/pkg/apis/utils/domain"
	"github.com/equinor/radix-operator/webhook/validation/genericvalidator"
	"github.com/robfig/cron/v3"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

const (
	minReplica = 0 // default is 1
	// MaxReplica Max number of replicas a deployment is allowed to have
	MaxReplica = 64
)

var (
	validResourceTypes       = []string{"memory", "cpu"}
	minimumMemoryRequirement = resource.MustParse("20M")
)

var (
	offlineValidators = []validatorFunc{
		applicationNameValidator,
		deprecatedPublicUsageValidator,
		componentJobNameValidator,
		componentValidator,
		jobValidator,
		externalDNSAliasValidator,
		dnsAliasValidator,
		dnsAppAliasValidator,
		secretValidator,
		envNameValidator,
		environmentEgressValidator,
		variableValidator,
		branchNameValidator,
		horizontalScalingValidator,
		volumeMountValidator,
		notificationValidator,
		cronScheduleValidator,
	}
)

// validatorFunc defines a validatorFunc function for a RadixApplication
type validatorFunc func(ctx context.Context, radixApplication *radixv1.RadixApplication) ([]string, []error)

type Validator struct {
	validators []validatorFunc
}

var _ genericvalidator.Validator[*radixv1.RadixApplication] = &Validator{}

func CreateOnlineValidator(client client.Client, cfg config.Config) *Validator {
	onlineValidators := []validatorFunc{
		createRRExistValidator(client),
		createDNSAliasAvailableValidator(client, cfg.Webhook.ReservedDNSAliases, cfg.Webhook.ReservedDNSAppAliases),
		createCertificateAutomationValidator(cfg.Common.CertificateAutomation),
		createNamespaceUsableValidator(client),
		createEnvironmentNameNotReservedValidator(client),
		createComponentAuthenticationValidator(cfg),
	}

	return &Validator{
		validators: append(onlineValidators, offlineValidators...),
	}
}

func CreateOfflineValidator() Validator {
	return Validator{
		validators: offlineValidators,
	}
}

func (validator *Validator) Validate(ctx context.Context, ra *radixv1.RadixApplication) (admission.Warnings, error) {
	var errs []error
	var wrns admission.Warnings
	for _, v := range validator.validators {
		wrn, err := v(ctx, ra)
		if len(err) > 0 {
			errs = append(errs, err...)
		}
		if len(wrn) > 0 {
			wrns = append(wrns, wrn...)
		}
	}

	return wrns, errors.Join(errs...)
}

func createRRExistValidator(kubeClient client.Client) validatorFunc {
	return func(ctx context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
		err := kubeClient.Get(ctx, client.ObjectKey{Name: ra.Name}, &radixv1.RadixRegistration{})
		if err != nil {
			if k8serrors.IsNotFound(err) {
				return nil, []error{ErrNoRadixApplication}
			}

			log.Ctx(ctx).Error().Err(err).Msg("failed to list existing RadixRegistrations")
			return nil, []error{err} // Something went wrong while listing existing RadixRegistrations, let the user try again
		}

		return nil, nil
	}
}

func componentJobNameValidator(_ context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
	componentNames := make(map[string]bool)
	for _, component := range ra.Spec.Components {
		componentNames[component.Name] = true
	}

	for _, job := range ra.Spec.Jobs {
		if componentNames[job.Name] {
			return nil, []error{fmt.Errorf("%s: %w", job.Name, ErrComponentJobNamesMustBeUnique)}
		}
	}

	return nil, nil
}

func deprecatedPublicUsageValidator(_ context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
	var warns []string

	for _, component := range ra.Spec.Components {
		//nolint:staticcheck
		if component.Public {
			warns = append(warns, fmt.Sprintf("component %s is using deprecated field public: %s", component.Name, WarnDeprecatedFieldPublicUsed))
		}
	}
	return warns, nil
}

func branchNameValidator(ctx context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
	for _, env := range ra.Spec.Environments {
		if env.Build.From == "" {
			continue
		}

		if len(env.Build.From) > 253 {
			return nil, []error{fmt.Errorf("environment %s branch from '%s': %w", env.Name, env.Build.From, ErrBranchFromTooLong)}
		}

		isValid := branch.IsValidPattern(env.Build.From)
		if !isValid {
			return nil, []error{fmt.Errorf("environment %s branch from '%s': %w", env.Name, env.Build.From, ErrInvalidBranchName)}
		}
	}
	return nil, nil
}

func applicationNameValidator(_ context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
	const maxApplicationNameLength = 40
	if len(ra.Name) > maxApplicationNameLength {
		return nil, []error{ErrApplicationNameTooLong}
	}

	return nil, nil
}

func jobValidator(ctx context.Context, app *radixv1.RadixApplication) ([]string, []error) {
	var wrns []string
	var errs []error
	for _, job := range app.Spec.Jobs {

		if err := validateComponentOrJobName(job.GetName(), "job"); err != nil {
			errs = append(errs, err)
		}

		if job.Image != "" && (job.SourceFolder != "" || job.DockerfileName != "") {
			wrns = append(wrns, fmt.Sprintf("job %s: %s", job.Name, WarnPublicImageComponentCannotHaveSourceOrDockerfileSetWithImage))
		}

		// Common resource requirements
		wrn, err := validateResourceRequirements(job.Resources)
		if err != nil {
			errs = append(errs, fmt.Errorf("job %s: %w", job.Name, err))
		}
		if len(wrn) > 0 {
			for _, w := range wrn {
				wrns = append(wrns, fmt.Sprintf("job %s: %s", job.Name, w))
			}
		}

		if err := validateMonitoring(&job); err != nil {
			errs = append(errs, fmt.Errorf("job %s: %w", job.Name, err))
		}

		if err := validateRuntime(job.Runtime); err != nil {
			errs = append(errs, fmt.Errorf("job %s: %w", job.Name, err))
		}

		if err := validateFailurePolicy(job.FailurePolicy); err != nil {
			errs = append(errs, fmt.Errorf("job %s: %w", job.Name, err))
		}

		for _, err := range validateJobSchedulerConfig(app, job) {
			errs = append(errs, fmt.Errorf("job %s: %w", job.Name, err))
		}

		for _, environment := range job.EnvironmentConfig {
			wrn, err := validateJobComponentEnvironment(app, job, environment)
			if err != nil {
				errs = append(errs, fmt.Errorf("invalid configuration for environment %s: %w", environment.Environment, err))
			}
			if len(wrn) > 0 {
				wrns = append(wrns, wrn...)
			}
		}

	}
	return wrns, errs
}

func validateJobComponentEnvironment(app *radixv1.RadixApplication, job radixv1.RadixJobComponent, environment radixv1.RadixJobComponentEnvironmentConfig) ([]string, error) {
	var errs []error
	var wrns []string

	if !doesEnvExist(app, environment.Environment) {
		errs = append(errs, fmt.Errorf("job %s in environment %s: %w", job.Name, environment.Environment, ErrEnvironmentReferencedByComponentDoesNotExist))
	}

	wrn, err := validateResourceRequirements(environment.Resources)
	if err != nil {
		errs = append(errs, fmt.Errorf("job %s in environment %s: %w", job.Name, environment.Environment, err))
	}
	if len(wrn) > 0 {
		for _, w := range wrn {
			wrns = append(wrns, fmt.Sprintf("job %s in environment %s: %s", job.Name, environment.Environment, w))
		}
	}

	if environmentHasDynamicTaggingButImageLacksTag(environment.ImageTagName, job.Image) {
		wrns = append(wrns, fmt.Sprintf("job %s in environment %s: %s", job.Name, environment.Environment, WarnComponentWithDynamicTagRequiresImageTag))
	}

	if err := validateRuntime(environment.Runtime); err != nil {
		errs = append(errs, fmt.Errorf("job %s in environment %s: %w", job.Name, environment.Environment, err))
	}

	if err := validateFailurePolicy(environment.FailurePolicy); err != nil {
		errs = append(errs, fmt.Errorf("job %s in environment %s: %w", job.Name, environment.Environment, err))
	}

	return wrns, errors.Join(errs...)
}

// validateJobSchedulerConfig ensures a job can be triggered in every environment it is
// enabled for. A schedulerPort or a job-level cron schedule applies to all environments.
// Otherwise, each enabled environment must define its own cron schedule.
func validateJobSchedulerConfig(app *radixv1.RadixApplication, job radixv1.RadixJobComponent) []error {
	if job.SchedulerPort != nil || job.Cron != nil {
		return nil
	}

	// The job has neither Scheduler Port or Cron Job,
	// we must ensure that every enabled environment has a cron schedule defined
	var errs []error
	enabledInAnyEnvironment := false
	for _, env := range app.Spec.Environments {
		if !job.GetEnabledForEnvironment(env.Name) {
			continue
		}
		enabledInAnyEnvironment = true

		hasCron := slice.Any(job.EnvironmentConfig, func(c radixv1.RadixJobComponentEnvironmentConfig) bool {
			return c.Environment == env.Name && c.Cron != nil
		})
		if !hasCron {
			errs = append(errs, fmt.Errorf("environment %s: %w", env.Name, ErrSchedulerPortOrCronRequiredForJob))
		}
	}
	if !enabledInAnyEnvironment {
		errs = append(errs, ErrSchedulerPortOrCronRequiredForJob)
	}
	return errs
}

func componentValidator(ctx context.Context, app *radixv1.RadixApplication) ([]string, []error) {
	var wrns []string
	var errs []error
	for _, component := range app.Spec.Components {

		if err := validateComponentOrJobName(component.GetName(), "component"); err != nil {
			errs = append(errs, err)
		}

		if component.Image != "" && (component.SourceFolder != "" || component.DockerfileName != "") {
			wrns = append(wrns, fmt.Sprintf("component %s: %s", component.Name, WarnPublicImageComponentCannotHaveSourceOrDockerfileSetWithImage))
		}

		if err := validatePublicPort(component); err != nil {
			errs = append(errs, err)
		}

		// Common resource requirements
		wrn, err := validateResourceRequirements(component.GetResources())
		if err != nil {
			errs = append(errs, fmt.Errorf("component %s: %w", component.Name, err))
		}
		if len(wrn) > 0 {
			for _, w := range wrn {
				wrns = append(wrns, fmt.Sprintf("component %s: %s", component.Name, w))
			}
		}

		if err := validateMonitoring(&component); err != nil {
			errs = append(errs, err)
		}

		if err := validateRuntime(component.GetRuntime()); err != nil {
			errs = append(errs, err)
		}

		if err := validateHealthChecks(component.HealthChecks); err != nil {
			errs = append(errs, fmt.Errorf("component %s: %w", component.Name, err))
		}

		for _, environment := range component.EnvironmentConfig {
			wrn, err := validateComponentEnvironment(app, component, environment)
			if err != nil {
				errs = append(errs, fmt.Errorf("invalid configuration for environment %s: %w", environment.Environment, err))
			}
			if len(wrn) > 0 {
				wrns = append(wrns, wrn...)
			}
		}
	}

	return wrns, errs
}

func validateComponentEnvironment(app *radixv1.RadixApplication, component radixv1.RadixComponent, environment radixv1.RadixEnvironmentConfig) ([]string, error) {
	var errs []error
	var wrns []string

	if !doesEnvExist(app, environment.Environment) {
		errs = append(errs, fmt.Errorf("environment %s referenced by component %s: %w", environment.Environment, component.Name, ErrEnvironmentReferencedByComponentDoesNotExist))
	}

	if err := validateReplica(component.Replicas); err != nil {
		errs = append(errs, fmt.Errorf("component %s replicas is invalid: %w", component.Name, err))
	}

	if err := validateReplica(environment.Replicas); err != nil {
		errs = append(errs, fmt.Errorf("component %s environment %s replicas is invalid: %w", component.Name, environment.Environment, err))
	}

	wrn, err := validateResourceRequirements(environment.Resources)
	if err != nil {
		errs = append(errs, fmt.Errorf("component %s in environment %s: %w", component.Name, environment.Environment, err))
	}
	if len(wrn) > 0 {
		for _, w := range wrn {
			wrns = append(wrns, fmt.Sprintf("component %s in environment %s: %s", component.Name, environment.Environment, w))
		}
	}

	if environmentHasDynamicTaggingButImageLacksTag(environment.ImageTagName, component.Image) {
		wrns = append(wrns, fmt.Sprintf("component %s in environment %s: %s", component.Name, environment.Environment, WarnComponentWithDynamicTagRequiresImageTag))
	}

	if err := validateRuntime(environment.Runtime); err != nil {
		errs = append(errs, fmt.Errorf("component %s in environment %s: %w", component.Name, environment.Environment, err))
	}

	if err := validateHealthChecks(environment.HealthChecks); err != nil {
		errs = append(errs, fmt.Errorf("component %s in environment %s: %w", component.Name, environment.Environment, err))
	}

	return wrns, errors.Join(errs...)
}

func envNameValidator(ctx context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
	for _, env := range ra.Spec.Environments {
		if len(ra.Name)+len(env.Name) > 62 {
			return nil, []error{fmt.Errorf("environment %s: %w", env.Name, ErrInvalidEnvironmentNameLength)}
		}
		for _, component := range ra.Spec.Components {
			//nolint:staticcheck // Public is supported for backwards compatibility.
			if len(component.PublicPort) == 0 && !component.Public {
				continue
			}
			namespace := utils.GetEnvironmentNamespace(ra.Name, env.Name)
			if len(domain.GetComponentHostname(component.Name, namespace)) > 63 {
				return nil, []error{fmt.Errorf("component %s in environment %s: %w", component.Name, env.Name, ErrInvalidHostnameLength)}
			}
		}

	}
	return nil, nil
}

func createNamespaceUsableValidator(kubeClient client.Client) validatorFunc {
	return func(ctx context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
		var errs []error

		existingNamespaces := &corev1.NamespaceList{}
		if err := kubeClient.List(ctx, existingNamespaces); err != nil {
			log.Ctx(ctx).Error().Err(err).Msg("failed to list existing namespaces")
			return nil, []error{ErrInternalError}
		}

		for _, env := range ra.Spec.Environments {
			envNs := utils.GetEnvironmentNamespace(ra.Name, env.Name)

			// Returns true if namespace exist, but does not belong to the application
			unavailableNs := slices.ContainsFunc(existingNamespaces.Items, func(ns corev1.Namespace) bool {
				if ns.Name != envNs {
					return false
				}
				// Namespace with the same name exists, check if it has the correct ownership label
				if val, exist := ns.Labels[kube.RadixAppLabel]; !exist || val != ra.Name {
					return true // namespace is not available for use
				}
				return false
			})
			if unavailableNs {
				errs = append(errs, fmt.Errorf("environment %s: %w", env.Name, ErrEnvironmentNameIsNotAvailable))
			}
		}
		return nil, errs
	}
}

// createEnvironmentNameNotReservedValidator rejects new environments whose namespace name <appName>-<envName> falls under the
// namespace prefix of a different registered application. Since application "a" with environment "b-prod" and application "a-b"
// with environment "prod" both resolve to namespace "a-b-prod", the longest registered application name that prefixes the
// namespace is considered its owner. The RadixEnvironment webhook enforces the same rule on create.
// An environment that already exists and is owned by this application is exempt, so registering a longer application name
// later does not block the existing application from updating its RadixApplication.
// This check gives early feedback when the RadixApplication is applied; the RadixEnvironment webhook, which reads directly
// from the API server, is the authoritative enforcement point when the operator creates the RadixEnvironment.
func createEnvironmentNameNotReservedValidator(kubeClient client.Client) validatorFunc {
	return func(ctx context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
		rrList := &radixv1.RadixRegistrationList{}
		if err := kubeClient.List(ctx, rrList); err != nil {
			log.Ctx(ctx).Error().Err(err).Msg("failed to list existing RadixRegistrations")
			return nil, []error{ErrInternalError}
		}

		longerAppNames := slice.FindAll(rrList.Items, func(rr radixv1.RadixRegistration) bool {
			return rr.Name != ra.Name && strings.HasPrefix(rr.Name, ra.Name+"-")
		})
		if len(longerAppNames) == 0 {
			return nil, nil
		}

		var errs []error
		for _, env := range ra.Spec.Environments {
			envNs := utils.GetEnvironmentNamespace(ra.Name, env.Name)
			reserved := slices.ContainsFunc(longerAppNames, func(rr radixv1.RadixRegistration) bool {
				return strings.HasPrefix(envNs, rr.Name+"-")
			})
			if !reserved {
				continue
			}

			owned, err := isExistingEnvironmentOwnedByApplication(ctx, kubeClient, ra.Name, env.Name)
			if err != nil {
				log.Ctx(ctx).Error().Err(err).Msg("failed to get existing RadixEnvironment")
				return nil, []error{ErrInternalError}
			}
			if !owned {
				errs = append(errs, fmt.Errorf("environment %s: %w", env.Name, ErrEnvironmentNameReserved))
			}
		}
		return nil, errs
	}
}

func isExistingEnvironmentOwnedByApplication(ctx context.Context, kubeClient client.Client, appName, envName string) (bool, error) {
	re := &radixv1.RadixEnvironment{}
	if err := kubeClient.Get(ctx, client.ObjectKey{Name: utils.GetEnvironmentNamespace(appName, envName)}, re); err != nil {
		if k8serrors.IsNotFound(err) {
			return false, nil
		}
		return false, err
	}
	return re.Spec.AppName == appName && re.Spec.EnvName == envName, nil
}

func cronScheduleValidator(_ context.Context, ra *radixv1.RadixApplication) ([]string, []error) {
	var errs []error

	for _, j := range ra.Spec.Jobs {
		errs = append(errs, validateCronSchedule(fmt.Sprintf("job %q", j.Name), j.Cron)...)
		for _, envConfig := range j.EnvironmentConfig {
			errs = append(errs, validateCronSchedule(fmt.Sprintf("job %q in environment %q", j.Name, envConfig.Environment), envConfig.Cron)...)
		}
	}

	return nil, errs
}

func validateCronSchedule(target string, cronSchedule *radixv1.CronSchedule) []error {
	if cronSchedule == nil {
		return nil
	}

	var errs []error
	if len(cronSchedule.Schedules) == 0 {
		errs = append(errs, fmt.Errorf("cron schedule for %s: %w", target, ErrCronScheduleEmpty))
	} else {
		for _, cs := range cronSchedule.Schedules {
			if _, err := cron.ParseStandard(cs); err != nil {
				errs = append(errs, fmt.Errorf("cron schedule %q for %s is invalid: %w (%v)", cs, target, ErrCronScheduleInvalid, err))
			}
		}
	}

	switch strings.TrimSpace(cronSchedule.Concurrency) {
	case "Allow", "Forbid", "Replace":
		// ok
	default:
		errs = append(errs, fmt.Errorf("cron concurrency %q for %s is invalid: %w", cronSchedule.Concurrency, target, ErrCronConcurrencyInvalid))
	}

	if cronSchedule.TimeZone != "" {
		if _, err := time.LoadLocation(cronSchedule.TimeZone); err != nil {
			errs = append(errs, fmt.Errorf("cron time zone %q for %s is invalid: %w (%v)", cronSchedule.TimeZone, target, ErrCronTimeZoneInvalid, err))
		}
	}

	return errs
}

func validateComponentOrJobName(componentName, componentType string) error {
	for _, aux := range []string{radixv1.OAuthProxyAuxiliaryComponentSuffix} {
		if strings.HasSuffix(componentName, fmt.Sprintf("-%s", aux)) {
			return fmt.Errorf("%s %s has invalid suffix %s: %w", componentType, componentName, aux, ErrComponentNameReservedSuffix)
		}
	}
	return nil
}

func environmentHasDynamicTaggingButImageLacksTag(environmentImageTag, componentImage string) bool {
	return environmentImageTag != "" &&
		(componentImage == "" ||
			!strings.HasSuffix(componentImage, radixv1.DynamicTagNameInEnvironmentConfig))
}

func doesEnvExist(app *radixv1.RadixApplication, name string) bool {
	return slice.Any(app.Spec.Environments, func(e radixv1.Environment) bool { return e.Name == name })
}

func doesComponentExistAndEnabled(app *radixv1.RadixApplication, componentName string, environment string) bool {
	for _, component := range app.Spec.Components {
		if component.Name == componentName {
			environmentConfig := component.GetEnvironmentConfigByName(environment)
			return component.GetEnabledForEnvironmentConfig(environmentConfig)
		}
	}
	return false
}

func doesComponentHaveAPublicPort(app *radixv1.RadixApplication, name string) bool {
	for _, component := range app.Spec.Components {
		if component.Name == name {
			//nolint:staticcheck
			return component.Public || component.PublicPort != ""
		}
	}
	return false
}

func validatePublicPort(component radixv1.RadixComponent) error {
	if component.PublicPort == "" {
		return nil
	}

	for _, port := range component.Ports {
		if port.Name == component.PublicPort {
			return nil // we found a match
		}
	}

	return fmt.Errorf("component %s: %w", component.Name, ErrPublicPortNotFound)
}

func validateMonitoring(component radixv1.RadixCommonComponent) error {
	monitoring := component.GetMonitoring()
	if monitoring == nil || !*monitoring {
		return nil // monitoring disabled
	}

	if len(component.GetPorts()) == 0 {
		return fmt.Errorf("component %s: %w", component.GetName(), ErrMonitoringNoPortsDefined)
	}

	monitoringConfig := component.GetMonitoringConfig()
	if monitoringConfig.PortName == "" {
		return nil // first port will be used
	}

	for _, p := range component.GetPorts() {
		if monitoringConfig.PortName == p.Name {
			return nil // we found a match
		}
	}

	return fmt.Errorf("component %s: %w", component.GetName(), ErrMonitoringNamedPortNotFound)
}

func componentHasPublicPort(component *radixv1.RadixComponent) bool {
	//nolint:staticcheck
	if component.Public && len(component.Ports) >= 1 {
		return true // first port is public
	}

	if component.PublicPort == "" {
		return false
	}

	for _, p := range component.GetPorts() {
		if p.Name == component.PublicPort {
			return true
		}
	}

	return false
}

func validateRuntime(runtime *radixv1.Runtime) error {
	if runtime == nil {
		return nil
	}

	if runtime.Architecture != "" && runtime.NodeType != nil {
		return ErrRuntimeArchitectureWithNodeType
	}
	return nil
}

func validateReplica(replica *int) error {
	if replica == nil {
		return nil
	}
	replicaValue := *replica
	if replicaValue > MaxReplica || replicaValue < minReplica {
		return ErrInvalidNumberOfReplicas
	}
	return nil
}

func validateHealthChecks(healthChecks *radixv1.RadixHealthChecks) error {
	if healthChecks == nil {
		return nil
	}

	var errs []error

	if err := validateProbe(healthChecks.StartupProbe); err != nil {
		errs = append(errs, fmt.Errorf("probe StartupProbe is invalid: %w", err))
	}
	if err := validateProbe(healthChecks.ReadinessProbe); err != nil {
		errs = append(errs, fmt.Errorf("probe ReadinessProbe is invalid: %w", err))
	}
	if err := validateProbe(healthChecks.LivenessProbe); err != nil {
		errs = append(errs, fmt.Errorf("probe LivenessProbe is invalid: %w", err))
	}

	// SuccessTreshold must be 0 (unset) or 1 for Startup Probe
	if healthChecks.StartupProbe != nil && healthChecks.StartupProbe.SuccessThreshold > 1 {
		errs = append(errs, fmt.Errorf("probe StartupProbe is invalid: %w", ErrSuccessThresholdMustBeOne))
	}

	// SuccessTreshold must be 0 (unset) or 1 for Liveness Probe
	if healthChecks.LivenessProbe != nil && healthChecks.LivenessProbe.SuccessThreshold > 1 {
		errs = append(errs, fmt.Errorf("probe LivenessProbe is invalid: %w", ErrSuccessThresholdMustBeOne))
	}

	return errors.Join(errs...)
}

func validateProbe(probe *radixv1.RadixProbe) error {
	if probe == nil {
		return nil
	}

	definedProbes := 0
	if probe.HTTPGet != nil {
		definedProbes++
	}

	if probe.TCPSocket != nil {
		definedProbes++
	}

	if probe.Exec != nil {
		definedProbes++
	}

	if probe.GRPC != nil {
		definedProbes++
	}

	if definedProbes > 1 {
		return ErrInvalidHealthCheckProbe
	}

	return nil
}

func validateFailurePolicy(failurePolicy *radixv1.RadixJobComponentFailurePolicy) error {
	if failurePolicy == nil || len(failurePolicy.Rules) == 0 {
		return nil
	}

	var errs []error
	for _, rule := range failurePolicy.Rules {
		if err := validateFailurePolicyRuleOnExitCodes(rule.OnExitCodes); err != nil {
			errs = append(errs, fmt.Errorf("invalid failure policy onExitCodes configuration: %w", err))
		}
	}

	return errors.Join(errs...)
}

func validateFailurePolicyRuleOnExitCodes(onExitCodes radixv1.RadixJobComponentFailurePolicyRuleOnExitCodes) error {
	if onExitCodes.Operator == radixv1.RadixJobComponentFailurePolicyRuleOnExitCodesOpIn &&
		slices.Contains(onExitCodes.Values, 0) {
		return ErrFailurePolicyRuleExitCodeZeroNotAllowedForInOperator
	}

	return nil
}

func getRadixCommonComponentByName(ra *radixv1.RadixApplication, componentName string) (*radixv1.RadixComponent, *radixv1.RadixJobComponent) {
	for _, radixComponent := range ra.Spec.Components {
		if strings.EqualFold(radixComponent.GetName(), componentName) {
			return &radixComponent, nil
		}
	}
	for _, radixJobComponent := range ra.Spec.Jobs {
		if strings.EqualFold(radixJobComponent.GetName(), componentName) {
			return nil, &radixJobComponent
		}
	}
	return nil, nil
}

func getComponentPort(radixComponent radixv1.RadixCommonComponent, port string) *radixv1.ComponentPort {
	for _, componentPort := range radixComponent.GetPorts() {
		if strings.EqualFold(strconv.Itoa(int(componentPort.Port)), port) {
			return &componentPort
		}
	}
	return nil
}

func validateResourceRequirements(resources radixv1.ResourceRequirements) ([]string, error) {
	var errs []error
	var wrns []string
	limitQuantities := make(map[string]resource.Quantity)
	for name, value := range resources.Limits {
		if len(value) > 0 {
			q, err := resource.ParseQuantity(value)
			if err != nil {
				errs = append(errs, fmt.Errorf("invalid limit resource %s quantity %s: %w", name, value, ErrInvalidResourceFormat))
			}
			if name == "memory" && q.Cmp(minimumMemoryRequirement) == -1 {
				wrns = append(wrns, fmt.Sprintf("memory limit %s %s", value, WarnMemoryResourceBelowRecommendedMinimum))
			}
			if name == "cpu" && q.Cmp(resource.MustParse("1k")) == 1 {
				errs = append(errs, fmt.Errorf("cpu limit %s is invalid, check node type for available core count: %w", value, ErrCPUResourceRequirementFormat))
			}
			if !slices.Contains(validResourceTypes, name) {
				errs = append(errs, fmt.Errorf("resource limit %s is invalid, only cpu or memory is allowed: %w", value, ErrInvalidResourceType))
			}
			limitQuantities[name] = q
		}
	}
	for name, value := range resources.Requests {
		q, err := resource.ParseQuantity(value)
		if err != nil {
			errs = append(errs, fmt.Errorf("invalid requested resource %s quantity %s: %w", name, value, ErrInvalidResourceFormat))
		}
		if limit, limitExist := limitQuantities[name]; limitExist && q.Cmp(limit) == 1 {
			errs = append(errs, fmt.Errorf("resource %s (req: %s, limit: %s): %w", name, q.String(), limit.String(), ErrRequestedResourceExceedsLimit))
		}

		if name == "memory" && q.Cmp(minimumMemoryRequirement) == -1 {
			wrns = append(wrns, fmt.Sprintf("memory request %s %s", value, WarnMemoryResourceBelowRecommendedMinimum))
		}
		if name == "cpu" && q.Cmp(resource.MustParse("1k")) == 1 {
			errs = append(errs, fmt.Errorf("cpu request %s is invalid, check node type for available core count: %w", value, ErrCPUResourceRequirementFormat))
		}
		if !slices.Contains(validResourceTypes, name) {
			errs = append(errs, fmt.Errorf("resource request %s is invalid, only cpu or memory is allowed: %w", value, ErrInvalidResourceType))
		}
	}

	return wrns, errors.Join(errs...)
}
