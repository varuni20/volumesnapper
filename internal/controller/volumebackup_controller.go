/*
Copyright 2025.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package controller

import (
	"context"
	"time"

	snapshotv1 "github.com/kubernetes-csi/external-snapshotter/client/v4/apis/volumesnapshot/v1"
	volumesnaphotv1 "github.com/varuni-dev/assignments/volumesnapper/api/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VolumeBackupReconciler reconciles a VolumeBackup object
type VolumeBackupReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=volumesnaphot.varuni-dev.com,resources=volumebackups,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=volumesnaphot.varuni-dev.com,resources=volumebackups/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=volumesnaphot.varuni-dev.com,resources=volumebackups/finalizers,verbs=update

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the VolumeBackup object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.21.0/pkg/reconcile
func (r *VolumeBackupReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := ctrl.Log.WithName("VolumeBackupReconciler").WithValues("volumebackup", req.NamespacedName)

	volBackup := &volumesnaphotv1.VolumeBackup{}
	if err := r.Get(ctx, req.NamespacedName, volBackup); err != nil {
		if client.IgnoreNotFound(err) != nil {
			log.Error(err, "unable to fetch VolumeBackup")
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}
	if volBackup.Status.SnapshotReady {
		log.Info("Backup is already complete, skipping task.")
		return ctrl.Result{}, nil
	}

	if volBackup.Status.SnapshotContentName == "" {
		log.Info("Creating backup for pvc", "pvc", volBackup.Spec.PVCName)

		// Create VolumeSnapshot
		volSnapshot := &snapshotv1.VolumeSnapshot{
			ObjectMeta: metav1.ObjectMeta{
				Name:      volBackup.Spec.SnapshotName,
				Namespace: volBackup.Namespace,
				OwnerReferences: []metav1.OwnerReference{
					*metav1.NewControllerRef(volBackup, volumesnaphotv1.GroupVersion.WithKind("VolumeBackup")),
				},
			},
			Spec: snapshotv1.VolumeSnapshotSpec{
				Source: snapshotv1.VolumeSnapshotSource{
					PersistentVolumeClaimName: &volBackup.Spec.PVCName,
				},
				VolumeSnapshotClassName: volBackup.Spec.SnapshotClassName,
			},
		}

		if err := r.Create(ctx, volSnapshot); err != nil {
			log.Error(err, "failed to create VolumeSnapshot")
			return ctrl.Result{}, err
		}

		log.Info("Backup creation started successfully")
	}

	volSnapshot := &snapshotv1.VolumeSnapshot{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: volBackup.Namespace, Name: volBackup.Spec.SnapshotName}, volSnapshot); err != nil {
		log.Error(err, "failed to get VolumeSnapshot")
		return ctrl.Result{}, err
	}

	if volSnapshot.Status == nil || volSnapshot.Status.ReadyToUse == nil || !*volSnapshot.Status.ReadyToUse {
		log.Info("Backup is not ready yet. I will try again in 5 seconds.")
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	if !volBackup.Status.SnapshotReady {
		volBackup.Status.SnapshotReady = true
		volBackup.Status.SnapshotContentName = *volSnapshot.Status.BoundVolumeSnapshotContentName
		now := metav1.Now()
		volBackup.Status.CreationTimestamp = &now
		if err := r.Status().Update(ctx, volBackup); err != nil {
			log.Error(err, "failed to update VolumeBackup status")
			return ctrl.Result{}, err
		}
		log.Info("Backup status updated successfully")
	}

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *VolumeBackupReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&volumesnaphotv1.VolumeBackup{}).
		Named("volumebackup").
		Complete(r)
}
