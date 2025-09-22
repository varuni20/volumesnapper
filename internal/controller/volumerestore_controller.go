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
	volumesnapshotv1 "github.com/varuni-dev/assignments/volumesnapper/api/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// VolumeRestoreReconciler reconciles a VolumeRestore object
type VolumeRestoreReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=volumesnaphot.varuni-dev.com,resources=volumerestores,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=volumesnaphot.varuni-dev.com,resources=volumerestores/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=volumesnaphot.varuni-dev.com,resources=volumerestores/finalizers,verbs=update

// Reconcile is part of the main kubernetes reconciliation loop which aims to
// move the current state of the cluster closer to the desired state.
// TODO(user): Modify the Reconcile function to compare the state specified by
// the VolumeRestore object against the actual cluster state, and then
// perform operations to make the cluster state reflect the state specified by
// the user.
//
// For more details, check Reconcile and its Result here:
// - https://pkg.go.dev/sigs.k8s.io/controller-runtime@v0.21.0/pkg/reconcile
func (r *VolumeRestoreReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := ctrl.Log.WithName("VolumeRestoreReconciler").WithValues("volumerestore", req.NamespacedName)

	// Fetch the VolumeRestore instance
	volRestore := &volumesnapshotv1.VolumeRestore{}
	if err := r.Get(ctx, req.NamespacedName, volRestore); err != nil {
		if client.IgnoreNotFound(err) != nil {
			log.Error(err, "unable to fetch VolumeRestore")
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	if volRestore.Status.PVCReady {
		log.Info("Restore is already complete, skipping task.")
		return ctrl.Result{}, nil
	}

	log.Info("Restoring from backup", "snapshot", volRestore.Spec.SnapshotName)

	// Define a new PVC object to be created from the snapshot
	newPVC := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			Name:      volRestore.Spec.RestorePVCName,
			Namespace: volRestore.Namespace,
			OwnerReferences: []metav1.OwnerReference{
				*metav1.NewControllerRef(volRestore, volumesnapshotv1.GroupVersion.WithKind("VolumeRestore")),
			},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
			StorageClassName: volRestore.Spec.StorageClassName,
			DataSource: &corev1.TypedLocalObjectReference{
				APIGroup: &snapshotv1.SchemeGroupVersion.Group,
				Kind:     "VolumeSnapshot",
				Name:     volRestore.Spec.SnapshotName,
			},
			Resources: corev1.VolumeResourceRequirements{},
		},
	}

	// Set the storage request if specified
	if err := r.Create(ctx, newPVC); err != nil {
		if client.IgnoreAlreadyExists(err) != nil {
			log.Error(err, "failed to create new PVC from snapshot")
			return ctrl.Result{}, err
		}
		log.Info("New PVC already exists, moving to next step.")
	} else {
		log.Info("New PVC created successfully from backup.")
	}

	pvcStatus := &corev1.PersistentVolumeClaim{}
	if err := r.Get(ctx, client.ObjectKey{Namespace: newPVC.Namespace, Name: newPVC.Name}, pvcStatus); err != nil {
		log.Error(err, "failed to get new PVC while waiting for it to be ready")
		return ctrl.Result{}, err
	}

	if pvcStatus.Status.Phase != corev1.ClaimBound {
		log.Info("Waiting for new pvc to be ready. I will try again in 5 seconds.")
		return ctrl.Result{RequeueAfter: 5 * time.Second}, nil
	}

	if !volRestore.Status.PVCReady {
		volRestore.Status.PVCReady = true
		now := metav1.Now()
		volRestore.Status.CreationTimestamp = &now
		if err := r.Status().Update(ctx, volRestore); err != nil {
			log.Error(err, "failed to update VolumeRestore status")
			return ctrl.Result{}, err
		}
		log.Info("VolumeRestore status updated successfully")
	}

	return ctrl.Result{}, nil
}

// SetupWithManager sets up the controller with the Manager.
func (r *VolumeRestoreReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&volumesnapshotv1.VolumeRestore{}).
		Named("volumerestore").
		Complete(r)
}
