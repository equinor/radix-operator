package batch

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
)

func Test_getJobImage(t *testing.T) {
	type args struct {
		jobComponentImage string
		imageTagName      string
		jobImage          string
	}
	tests := []struct {
		name string
		args args
		want string
	}{
		{name: "image without repo and tag, no imageTagName", args: args{jobComponentImage: "alpine", imageTagName: ""}, want: "alpine"},
		{name: "image with repo, no tag, no imageTagName", args: args{jobComponentImage: "somerepo/alpine", imageTagName: ""}, want: "somerepo/alpine"},
		{name: "image with repo, org, no tag, no imageTagName", args: args{jobComponentImage: "somerepo/org/alpine", imageTagName: ""}, want: "somerepo/org/alpine"},
		{name: "image with repo and domain, org, no tag, no imageTagName", args: args{jobComponentImage: "somerepo.com/org/alpine", imageTagName: ""}, want: "somerepo.com/org/alpine"},
		{name: "image without repo and tag, no imageTagName", args: args{jobComponentImage: "alpine:abc", imageTagName: ""}, want: "alpine:abc"},
		{name: "image with repo and tag, no imageTagName", args: args{jobComponentImage: "somerepo/alpine:abc", imageTagName: ""}, want: "somerepo/alpine:abc"},
		{name: "image with repo, org and tag, no imageTagName", args: args{jobComponentImage: "somerepo/org/alpine:abc", imageTagName: ""}, want: "somerepo/org/alpine:abc"},
		{name: "image with repo and domain, org and tag, no imageTagName", args: args{jobComponentImage: "somerepo.com/org/alpine:abc", imageTagName: ""}, want: "somerepo.com/org/alpine:abc"},
		{name: "image without repo and tag, with imageTagName", args: args{jobComponentImage: "alpine", imageTagName: "dfe"}, want: "alpine:dfe"},
		{name: "image with repo, no tag, with imageTagName", args: args{jobComponentImage: "somerepo/alpine", imageTagName: "dfe"}, want: "somerepo/alpine:dfe"},
		{name: "image with repo, org, no tag, with imageTagName", args: args{jobComponentImage: "somerepo/org/alpine", imageTagName: "dfe"}, want: "somerepo/org/alpine:dfe"},
		{name: "image with repo and domain, org, no tag, with imageTagName", args: args{jobComponentImage: "somerepo.com/org/alpine", imageTagName: "dfe"}, want: "somerepo.com/org/alpine:dfe"},
		{name: "image without repo and tag, with imageTagName", args: args{jobComponentImage: "alpine:abc", imageTagName: "dfe"}, want: "alpine:dfe"},
		{name: "image with repo and tag, with imageTagName", args: args{jobComponentImage: "somerepo/alpine:abc", imageTagName: "dfe"}, want: "somerepo/alpine:dfe"},
		{name: "image with repo, org and tag, with imageTagName", args: args{jobComponentImage: "somerepo/org/alpine:abc", imageTagName: "dfe"}, want: "somerepo/org/alpine:dfe"},
		{name: "image with repo and domain, org and tag, with imageTagName", args: args{jobComponentImage: "somerepo.com/org/alpine:abc", imageTagName: "dfe"}, want: "somerepo.com/org/alpine:dfe"},
		{name: "image with image, no imageTagName", args: args{jobComponentImage: "somerepo.com/org/alpine:abc", jobImage: "otherrepo.com/org/alpine:abc"}, want: "otherrepo.com/org/alpine:abc"},
		{name: "image with image, with imageTagName", args: args{jobComponentImage: "somerepo.com/org/alpine:abc", jobImage: "otherrepo.com/org/alpine:abc", imageTagName: "dfe"}, want: "otherrepo.com/org/alpine:dfe"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jobComponent := radixv1.RadixDeployJobComponent{Image: tt.args.jobComponentImage}
			radixBatch := radixv1.RadixBatchJob{ImageTagName: tt.args.imageTagName, Image: tt.args.jobImage}
			if gotImage := getJobImage(&jobComponent, &radixBatch); gotImage != tt.want {
				t.Errorf("getJobImage() = %v, want %v", gotImage, tt.want)
			}
		})
	}
}

func Test_Variables(t *testing.T) {
	type args struct {
		jobComponentVariables map[string]string
		jobVariables          map[string]string
	}
	const jobName1 = "job1"
	tests := []struct {
		name string
		args args
		want map[string]string
	}{
		{name: "no component and image env vars", args: args{}, want: map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: jobName1}},
		{name: "component env vars, no image env vars", args: args{
			jobComponentVariables: map[string]string{"VAR1": "value1", "VAR2": "value2"},
		}, want: map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: jobName1, "VAR1": "value1", "VAR2": "value2"}},
		{name: "no component env vars, image env vars", args: args{
			jobVariables: map[string]string{"VAR1": "value1", "VAR2": "value2"},
		}, want: map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: jobName1, "VAR1": "value1", "VAR2": "value2"}},
		{name: "component env vars, image env vars", args: args{
			jobComponentVariables: map[string]string{"VAR1": "value1", "VAR2": "value2"},
			jobVariables:          map[string]string{"VAR2": "value11", "VAR3": "value3"},
		}, want: map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: jobName1, "VAR1": "value1", "VAR2": "value11", "VAR3": "value3"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			jobComponent := radixv1.RadixDeployJobComponent{EnvironmentVariables: tt.args.jobComponentVariables}
			radixBatchJob := radixv1.RadixBatchJob{Variables: tt.args.jobVariables}
			kubeUtil, err := kube.New(fake.NewSimpleClientset(), nil, nil, nil)
			require.NoError(t, err, "should not return error when creating kubeUtil")
			s := syncer{kubeUtil: kubeUtil}
			envVars, err := s.getContainerEnvironmentVariables(context.Background(), &radixv1.RadixDeployment{}, &jobComponent, &radixBatchJob, jobName1)
			require.NoError(t, err, "should not return error when getting environment variables")
			envVarMap := make(map[string]string)
			for _, envVar := range envVars {
				envVarMap[envVar.Name] = envVar.Value
			}
			for expectedName, expectedValue := range tt.want {
				assert.Equal(t, expectedValue, envVarMap[expectedName], "should return expected environment variable for key %s", expectedName)
			}
		})
	}
}

func Test_GetJobCommandAndArgs(t *testing.T) {
	type scenario struct {
		jobCommand       *[]string
		jobArgs          *[]string
		componentCommand []string
		componentArgs    []string
		wantCommand      []string
		wantArgs         []string
	}
	scenarios := map[string]scenario{
		"job command and args are not set": {
			jobCommand:  nil,
			jobArgs:     nil,
			wantCommand: nil,
			wantArgs:    nil,
		},
		"job single command is set": {
			jobCommand:  new([]string{"bash"}),
			jobArgs:     nil,
			wantCommand: []string{"bash"},
			wantArgs:    nil,
		},
		"job command with arguments is set": {
			jobCommand:  new([]string{"sh", "-c", "echo hello"}),
			jobArgs:     nil,
			wantCommand: []string{"sh", "-c", "echo hello"},
			wantArgs:    nil,
		},
		"job command is set and args are set": {
			jobCommand:  new([]string{"sh", "-c"}),
			jobArgs:     new([]string{"echo hello"}),
			wantCommand: []string{"sh", "-c"},
			wantArgs:    []string{"echo hello"},
		},
		"job only args are set": {
			jobCommand:  nil,
			jobArgs:     new([]string{"--verbose", "--output=json"}),
			wantCommand: nil,
			wantArgs:    []string{"--verbose", "--output=json"},
		},
		"job and component command and args are set, job takes precedence": {
			jobCommand:       new([]string{"job-cmd"}),
			jobArgs:          new([]string{"job-arg1", "job-arg2"}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"job-cmd"},
			wantArgs:         []string{"job-arg1", "job-arg2"},
		},
		"job command set, component args set, job command takes precedence, args from component": {
			jobCommand:       new([]string{"job-cmd"}),
			jobArgs:          nil,
			componentCommand: nil,
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"job-cmd"},
			wantArgs:         []string{"comp-arg1", "comp-arg2"},
		},
		"job args set, component command set, job args take precedence, command from component": {
			jobCommand:       nil,
			jobArgs:          new([]string{"job-arg1", "job-arg2"}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    nil,
			wantCommand:      []string{"comp-cmd"},
			wantArgs:         []string{"job-arg1", "job-arg2"},
		},
		"only component command and args set": {
			jobCommand:       nil,
			jobArgs:          nil,
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"comp-cmd"},
			wantArgs:         []string{"comp-arg1", "comp-arg2"},
		},
		"job command set, component command and args set, job command takes precedence, args from component": {
			jobCommand:       new([]string{"job-cmd"}),
			jobArgs:          nil,
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"job-cmd"},
			wantArgs:         []string{"comp-arg1", "comp-arg2"},
		},
		"job args set, component command and args set, job args take precedence, command from component": {
			jobCommand:       nil,
			jobArgs:          new([]string{"job-arg1", "job-arg2"}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"comp-cmd"},
			wantArgs:         []string{"job-arg1", "job-arg2"},
		},
		"job command is empty array, component command set, job command overrides to empty": {
			jobCommand:       new([]string{}),
			jobArgs:          nil,
			componentCommand: []string{"comp-cmd"},
			componentArgs:    nil,
			wantCommand:      []string{},
			wantArgs:         nil,
		},
		"job args is empty array, component args set, job args overrides to empty": {
			jobCommand:       nil,
			jobArgs:          new([]string{}),
			componentCommand: nil,
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      nil,
			wantArgs:         []string{},
		},
		"job command and args are empty arrays, component command and args set, job overrides to empty": {
			jobCommand:       new([]string{}),
			jobArgs:          new([]string{}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{},
			wantArgs:         []string{},
		},
	}

	for name, tt := range scenarios {
		t.Run(name, func(t *testing.T) {
			jobComponent := radixv1.RadixDeployJobComponent{Command: tt.componentCommand, Args: tt.componentArgs}
			radixBatch := radixv1.RadixBatchJob{Command: tt.jobCommand, Args: tt.jobArgs}
			gotCommand := getJobCommand(&jobComponent, &radixBatch)
			assert.ElementsMatch(t, tt.wantCommand, gotCommand, "getJobCommand() should return expected command")
			gotArgs := getJobArgs(&jobComponent, &radixBatch)
			assert.ElementsMatch(t, tt.wantArgs, gotArgs, "getJobArgs() should return expected args")
		})
	}
}

func Test_isSafeToRestart(t *testing.T) {
	const threshold int64 = 600
	tests := map[string]struct {
		safeToRestart    *bool
		timeLimitSeconds *int64
		expected         bool
	}{
		"explicit true wins over low time limit":   {safeToRestart: new(true), timeLimitSeconds: new(int64(1)), expected: true},
		"explicit false wins over high time limit": {safeToRestart: new(false), timeLimitSeconds: new(int64(100000)), expected: false},
		"time limit below threshold":               {timeLimitSeconds: new(threshold - 1), expected: false},
		"time limit equal to threshold":            {timeLimitSeconds: new(threshold), expected: true},
		"time limit above threshold":               {timeLimitSeconds: new(threshold + 1), expected: true},
		"no safeToRestart and no time limit":       {expected: true},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			assert.Equal(t, tt.expected, isSafeToRestart(tt.safeToRestart, tt.timeLimitSeconds, threshold))
			// The annotation must always agree with the PDB decision
			annotation := getSafeToRestartAnnotations(tt.safeToRestart, tt.timeLimitSeconds, threshold)
			assert.Equal(t, annotations.ForClusterAutoscalerSafeToEvict(tt.expected), annotation)
		})
	}
}

// pdbTestEnv creates a RadixBatch with one batch job and the RadixDeployment it refers to, and returns the namespace and batch.
func (s *syncerTestSuite) pdbTestEnv(batchJob radixv1.RadixBatchJob, component radixv1.RadixDeployJobComponent, status radixv1.RadixBatchStatus) (string, *radixv1.RadixBatch) {
	const appName, envName, rdName, batchName = "any-app", "any-env", "any-rd", "any-batch"
	namespace := utils.GetEnvironmentNamespace(appName, envName)
	component.Name = "compute"
	component.Image = "any-image"

	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  component.Name,
			},
			Jobs: []radixv1.RadixBatchJob{batchJob},
		},
		Status: status,
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{AppName: appName, Jobs: []radixv1.RadixDeployJobComponent{component}}, //nolint:staticcheck // AppName is deprecated but still read by the syncer, like in syncer_test.go
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	s.applyRadixDeploymentEnvVarsConfigMaps(s.kubeUtil, rd)
	return namespace, batch
}

func (s *syncerTestSuite) Test_BatchJobPDB_CreatedOnlyWhenNotSafeToRestart() {
	const threshold int64 = 600
	tests := map[string]struct {
		componentSafeToRestart    *bool
		componentTimeLimitSeconds *int64
		batchJobSafeToRestart     *bool
		batchJobTimeLimitSeconds  *int64
		expectPDB                 bool
	}{
		"component safeToRestart false":                     {componentSafeToRestart: new(false), expectPDB: true},
		"component safeToRestart true":                      {componentSafeToRestart: new(true), expectPDB: false},
		"time limit below threshold":                        {componentTimeLimitSeconds: new(threshold - 1), expectPDB: true},
		"time limit above threshold":                        {componentTimeLimitSeconds: new(threshold + 1), expectPDB: false},
		"no safeToRestart and no time limit":                {expectPDB: false},
		"batch job safeToRestart false overrides component": {componentSafeToRestart: new(true), batchJobSafeToRestart: new(false), expectPDB: true},
		"batch job safeToRestart true overrides component":  {componentSafeToRestart: new(false), batchJobSafeToRestart: new(true), expectPDB: false},
		"batch job time limit below threshold overrides":    {componentTimeLimitSeconds: new(threshold + 1), batchJobTimeLimitSeconds: new(threshold - 1), expectPDB: true},
	}
	for name, tt := range tests {
		s.Run(name, func() {
			batchJob := radixv1.RadixBatchJob{Name: "any-job", SafeToRestart: tt.batchJobSafeToRestart, TimeLimitSeconds: tt.batchJobTimeLimitSeconds}
			component := radixv1.RadixDeployJobComponent{SafeToRestart: tt.componentSafeToRestart, TimeLimitSeconds: tt.componentTimeLimitSeconds}
			namespace, batch := s.pdbTestEnv(batchJob, component, radixv1.RadixBatchStatus{})

			sut := s.createSyncer(batch, config.Config{Operator: config.OperatorConfig{BatchSafeToRestartJobThreshold: threshold}})
			s.Require().NoError(sut.OnSync(context.Background()))

			pdbs, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(namespace).List(context.Background(), metav1.ListOptions{})
			s.Require().NoError(err)
			if !tt.expectPDB {
				s.Empty(pdbs.Items)
				return
			}
			kubeJobName := getKubeJobName(batch.Name, batchJob.Name)
			s.Require().Len(pdbs.Items, 1)
			pdb := pdbs.Items[0]
			s.Equal(utils.GetJobPDBName(kubeJobName), pdb.Name)
			s.Equal(kubeJobName, pdb.Spec.Selector.MatchLabels[batchv1.JobNameLabel])
			s.Require().Len(pdb.OwnerReferences, 1)
			s.Equal("Job", pdb.OwnerReferences[0].Kind)
			s.Equal(kubeJobName, pdb.OwnerReferences[0].Name)
		})
	}
}

func (s *syncerTestSuite) Test_BatchJobPDB_AlreadyExists_ReturnsNoError() {
	batchJob := radixv1.RadixBatchJob{Name: "any-job"}
	namespace, batch := s.pdbTestEnv(batchJob, radixv1.RadixDeployJobComponent{SafeToRestart: new(false)}, radixv1.RadixBatchStatus{})
	kubeJobName := getKubeJobName(batch.Name, batchJob.Name)
	existingPDB := utils.GetJobPDBConfig(&batchv1.Job{ObjectMeta: metav1.ObjectMeta{Name: kubeJobName, Namespace: namespace}})
	_, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(namespace).Create(context.Background(), existingPDB, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	pdbs, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().NoError(err)
	s.Len(pdbs.Items, 1)
}

func (s *syncerTestSuite) Test_BatchJobPDB_SecondSyncDoesNotFail() {
	batchJob := radixv1.RadixBatchJob{Name: "any-job"}
	namespace, batch := s.pdbTestEnv(batchJob, radixv1.RadixDeployJobComponent{SafeToRestart: new(false)}, radixv1.RadixBatchStatus{})

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batch.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	sut = s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	pdbs, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().NoError(err)
	s.Len(pdbs.Items, 1)
}

func (s *syncerTestSuite) Test_BatchJobPDB_Restart_ReplacesStalePDB() {
	const oldRestart, newRestart = "2020-01-01T07:00:00Z", "2020-01-01T08:00:00Z"
	const staleMarker = "stale"
	batchJob := radixv1.RadixBatchJob{Name: "any-job", Restart: newRestart}
	status := radixv1.RadixBatchStatus{
		Condition:   radixv1.RadixBatchCondition{Type: radixv1.BatchConditionTypeCompleted},
		JobStatuses: []radixv1.RadixBatchJobStatus{{Name: batchJob.Name, Phase: radixv1.BatchJobPhaseSucceeded, Restart: oldRestart}},
	}
	namespace, batch := s.pdbTestEnv(batchJob, radixv1.RadixDeployJobComponent{SafeToRestart: new(false)}, status)

	// The old Job and its PDB (same name as the PDB of the new Job) are left from before the restart
	kubeJobName := getKubeJobName(batch.Name, batchJob.Name)
	oldJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
		Name:   kubeJobName,
		Labels: radixlabels.Merge(radixlabels.ForBatchName(batch.Name), radixlabels.ForBatchJobName(batchJob.Name)),
	}}
	_, err := s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), oldJob, metav1.CreateOptions{})
	s.Require().NoError(err)
	stalePDB := utils.GetJobPDBConfig(oldJob)
	stalePDB.Annotations = map[string]string{staleMarker: "true"}
	_, err = s.kubeClient.PolicyV1().PodDisruptionBudgets(namespace).Create(context.Background(), stalePDB, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	pdbs, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().NoError(err)
	s.Require().Len(pdbs.Items, 1)
	s.Equal(utils.GetJobPDBName(kubeJobName), pdbs.Items[0].Name)
	s.NotContains(pdbs.Items[0].Annotations, staleMarker, "the stale PDB must be replaced by a new one")
}
