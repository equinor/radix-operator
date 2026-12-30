//nolint:staticcheck
package batch

import (
	"context"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/equinor/radix-operator/pkg/apis/volumemount"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	volumesTestAppName      = "any-app"
	volumesTestNamespace    = "any-app-dev"
	volumesTestJobComponent = "compute"
	volumesTestBatchName    = "any-batch"
	volumesTestBatchJobName = "job1"
)

func volumesTestRd(name, container string) *radixv1.RadixDeployment {
	return &radixv1.RadixDeployment{
		Name: name, Namespace: volumesTestNamespace,
		Spec: radixv1.RadixDeploymentSpec{
			AppName:     volumesTestAppName,
			Environment: "dev",
			Jobs: []radixv1.RadixDeployJobComponent{{
				Name:    volumesTestJobComponent,
				Payload: &radixv1.RadixJobComponentPayload{Path: "/mnt/payload"},
				VolumeMounts: []radixv1.RadixVolumeMount{
					{Name: "blob", Path: "/mnt/blob", BlobFuse2: &radixv1.RadixBlobFuse2VolumeMount{Container: container}},
					{Name: "tmp", Path: "/mnt/tmp", EmptyDir: &radixv1.RadixEmptyDirVolumeMount{SizeLimit: resource.MustParse("1Mi")}},
				},
			}},
		},
	}
}

func volumesTestBatch(rdName string) *radixv1.RadixBatch {
	return &radixv1.RadixBatch{
		Name: volumesTestBatchName, Namespace: volumesTestNamespace, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  volumesTestJobComponent,
			},
			Jobs: []radixv1.RadixBatchJob{{Name: volumesTestBatchJobName, PayloadSecretRef: &radixv1.PayloadSecretKeySelector{
				Name: "payload-secret", Key: "payload-key",
			}}},
		},
	}
}

func (s *syncerTestSuite) createVolumesTestResources(batch *radixv1.RadixBatch, rds ...*radixv1.RadixDeployment) *radixv1.RadixBatch {
	s.createNamespace(volumesTestNamespace, volumesTestAppName)
	for _, rd := range rds {
		s.createRD(volumesTestNamespace, rd)
	}
	payloadSecret := &corev1.Secret{
		Name: "payload-secret", Namespace: volumesTestNamespace, Labels: radixlabels.Merge(radixlabels.ForComponentName(volumesTestJobComponent), radixlabels.ForJobScheduleJobType(), radixlabels.ForRadixSecretType(kube.RadixSecretJobPayload)),
		Data: map[string][]byte{"payload-key": []byte("any")},
	}
	s.createSecret(volumesTestNamespace, payloadSecret)
	return s.createBatch(volumesTestNamespace, batch)
}

func (s *syncerTestSuite) getSingleKubeJob() batchv1.Job {
	jobs := s.listJobs(volumesTestNamespace)
	s.Require().Len(jobs.Items, 1)
	return jobs.Items[0]
}

func blobClaimName(job batchv1.Job) string {
	for _, v := range job.Spec.Template.Spec.Volumes {
		if v.PersistentVolumeClaim != nil {
			return v.PersistentVolumeClaim.ClaimName
		}
	}
	return ""
}

func (s *syncerTestSuite) assertVolumesAndMountsAreConsistent(job batchv1.Job) {
	volumeNames := map[string]struct{}{}
	for _, v := range job.Spec.Template.Spec.Volumes {
		volumeNames[v.Name] = struct{}{}
	}
	s.Len(volumeNames, len(job.Spec.Template.Spec.Volumes), "volume names must be unique")
	for _, m := range job.Spec.Template.Spec.Containers[0].VolumeMounts {
		s.Contains(volumeNames, m.Name, "volume mount %s has no volume", m.Name)
	}
	s.Len(job.Spec.Template.Spec.Containers[0].VolumeMounts, len(job.Spec.Template.Spec.Volumes))
}

func (s *syncerTestSuite) Test_Volumes_EnsuredBeforeJobIsCreated() {
	rd := volumesTestRd("any-rd", "container1")
	batch := s.createVolumesTestResources(volumesTestBatch(rd.Name), rd)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	job := s.getSingleKubeJob()
	s.assertVolumesAndMountsAreConsistent(job)
	s.Len(job.Spec.Template.Spec.Volumes, 3, "blob, emptyDir and payload volumes")
	claimName := blobClaimName(job)
	s.Require().NotEmpty(claimName)
	pvc := &corev1.PersistentVolumeClaim{}
	s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: volumesTestNamespace, Name: claimName}, pvc), "the claim used by the job must exist")
	s.Equal(volumesTestJobComponent, pvc.Labels[kube.RadixComponentLabel])
	pv := &corev1.PersistentVolume{}
	s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Name: pvc.Spec.VolumeName}, pv))
	s.Equal(claimName, pv.Spec.ClaimRef.Name)
	s.Equal("container1", pv.Spec.CSI.VolumeAttributes["containerName"])
}

func (s *syncerTestSuite) Test_Volumes_BatchForOlderRdGetsStorageOfThatRd() {
	olderRd := volumesTestRd("older-rd", "oldcontainer")
	activeRd := volumesTestRd("active-rd", "newcontainer")
	activeRd.Status.Condition = radixv1.DeploymentActive
	batch := s.createVolumesTestResources(volumesTestBatch(olderRd.Name), olderRd, activeRd)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	job := s.getSingleKubeJob()
	pvc := &corev1.PersistentVolumeClaim{}
	s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: volumesTestNamespace, Name: blobClaimName(job)}, pvc))
	pv := &corev1.PersistentVolume{}
	s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Name: pvc.Spec.VolumeName}, pv))
	s.Equal("oldcontainer", pv.Spec.CSI.VolumeAttributes["containerName"])
}

func (s *syncerTestSuite) Test_Volumes_NotEnsuredWhenNoJobIsCreated() {
	rd := volumesTestRd("any-rd", "container1")
	batch := volumesTestBatch(rd.Name)
	batch = s.createVolumesTestResources(batch, rd)
	existingJob := &batchv1.Job{
		Name: getKubeJobName(volumesTestBatchName, volumesTestBatchJobName), Namespace: volumesTestNamespace,
		Labels: radixlabels.Merge(radixlabels.ForBatchName(volumesTestBatchName), radixlabels.ForBatchJobName(volumesTestBatchJobName))}
	s.createJob(volumesTestNamespace, existingJob)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	pvcs := &corev1.PersistentVolumeClaimList{}
	s.Require().NoError(s.dynamicClient.List(context.Background(), pvcs, client.InNamespace(volumesTestNamespace)))
	s.Empty(pvcs.Items)
	pvs := &corev1.PersistentVolumeList{}
	s.Require().NoError(s.dynamicClient.List(context.Background(), pvs))
	s.Empty(pvs.Items)
}

func (s *syncerTestSuite) Test_Volumes_EnsuredOnRestart() {
	rd := volumesTestRd("any-rd", "container1")
	batch := volumesTestBatch(rd.Name)
	batch.Spec.Jobs[0].Restart = "2020-01-01T08:00:00Z"
	batch.Status = radixv1.RadixBatchStatus{
		Condition:   radixv1.RadixBatchCondition{Type: radixv1.BatchConditionTypeCompleted},
		JobStatuses: []radixv1.RadixBatchJobStatus{{Name: volumesTestBatchJobName, Phase: radixv1.BatchJobPhaseSucceeded}},
	}
	batch = s.createVolumesTestResources(batch, rd)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	job := s.getSingleKubeJob()
	s.assertVolumesAndMountsAreConsistent(job)
	err := s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: volumesTestNamespace, Name: blobClaimName(job)}, &corev1.PersistentVolumeClaim{})
	s.NoError(err)
}

func (s *syncerTestSuite) createOrphanPvc(name string) {
	pvc := &corev1.PersistentVolumeClaim{
		Name: name, Namespace: volumesTestNamespace,
		Labels: map[string]string{kube.RadixAppLabel: volumesTestAppName, kube.RadixComponentLabel: volumesTestJobComponent, kube.RadixVolumeMountNameLabel: "removed"}}
	s.Require().NoError(s.dynamicClient.Create(context.Background(), pvc))
}

func (s *syncerTestSuite) pvcExists(name string) bool {
	err := s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: volumesTestNamespace, Name: name}, &corev1.PersistentVolumeClaim{})
	return err == nil
}

func (s *syncerTestSuite) Test_Volumes_NeverDeleted() {
	olderRd := volumesTestRd("older-rd", "oldcontainer")
	activeRd := volumesTestRd("active-rd", "newcontainer")
	activeRd.Status.Condition = radixv1.DeploymentActive
	batch := s.createVolumesTestResources(volumesTestBatch(olderRd.Name), olderRd, activeRd)
	_, _, err := volumemount.EnsureComponentVolumes(context.Background(), s.dynamicClient, volumesTestAppName, activeRd, &activeRd.Spec.Jobs[0])
	s.Require().NoError(err)
	activePvcs := &corev1.PersistentVolumeClaimList{}
	s.Require().NoError(s.dynamicClient.List(context.Background(), activePvcs, client.InNamespace(volumesTestNamespace)))
	s.Require().Len(activePvcs.Items, 1)
	activeClaimName := activePvcs.Items[0].Name
	s.createOrphanPvc("pvc-orphan")

	s.Require().NoError(s.createSyncer(batch, config.Config{}).OnSync(context.Background()))
	batchClaimName := blobClaimName(s.getSingleKubeJob())
	s.NotEqual(activeClaimName, batchClaimName, "the batch must get the storage of the RadixDeployment it references")

	// Stopping the job deletes the Kubernetes Job, and completes the batch
	batch = s.getBatch(volumesTestNamespace, batch.Name)
	batch.Spec.Jobs[0].Stop = new(true)
	s.Require().NoError(s.dynamicClient.Update(context.Background(), batch))
	s.Require().NoError(s.createSyncer(batch, config.Config{}).OnSync(context.Background()))
	batch = s.getBatch(volumesTestNamespace, batch.Name)
	s.Require().Equal(radixv1.BatchConditionTypeCompleted, batch.Status.Condition.Type)

	for _, name := range []string{activeClaimName, batchClaimName, "pvc-orphan"} {
		s.True(s.pvcExists(name), "the RadixBatch sync must not delete PVC %s", name)
	}
}
