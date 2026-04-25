package controller

import (
	"bytes"
	"context"
	"fmt"
	"strings"

	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/remotecommand"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	logf "sigs.k8s.io/controller-runtime/pkg/log"

	appsv1alpha1 "kiszka.local/minecraft-operator/api/v1alpha1"
)

const minecraftFinalizer = "apps.kiszka.local/finalizer"

type MinecraftServerReconciler struct {
	client.Client
	Scheme *runtime.Scheme
}

// +kubebuilder:rbac:groups=apps.kiszka.local,resources=minecraftservers,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=apps.kiszka.local,resources=minecraftservers/status,verbs=get;update;patch
// +kubebuilder:rbac:groups=apps.kiszka.local,resources=minecraftservers/finalizers,verbs=update
// +kubebuilder:rbac:groups=apps,resources=statefulsets,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=core,resources=services,verbs=get;list;watch;create;update;patch;delete
// +kubebuilder:rbac:groups=core,resources=pods/exec,verbs=create
// +kubebuilder:rbac:groups=core,resources=pods,verbs=get;list;watch

func (r *MinecraftServerReconciler) Reconcile(ctx context.Context, req ctrl.Request) (ctrl.Result, error) {
	log := logf.FromContext(ctx)
	minecraftServer := &appsv1alpha1.MinecraftServer{}
	err := r.Get(ctx, req.NamespacedName, minecraftServer)
	if err != nil {
		// When user delete the resource cut off the loop
		if errors.IsNotFound(err) {
			return ctrl.Result{}, nil
		}
		return ctrl.Result{}, err
	}
	log.Info("Server info", "Name", minecraftServer.Name, "Ram", minecraftServer.Spec.Memory, "CPU", minecraftServer.Spec.CPU)

	if minecraftServer.DeletionTimestamp != nil {
		if controllerutil.ContainsFinalizer(minecraftServer, minecraftFinalizer) {
			_ = r.runRconSave(ctx, minecraftServer)
			controllerutil.RemoveFinalizer(minecraftServer, minecraftFinalizer)
			err := r.Update(ctx, minecraftServer)
			if err != nil {
				return ctrl.Result{}, err
			}
		}
		return ctrl.Result{}, nil
	}
	if !controllerutil.ContainsFinalizer(minecraftServer, minecraftFinalizer) {
		controllerutil.AddFinalizer(minecraftServer, minecraftFinalizer)
		err := r.Update(ctx, minecraftServer)
		if err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}

	//STATEFULSET LOGIC
	foundStatefulSet := &appsv1.StatefulSet{}
	err = r.Get(ctx, client.ObjectKey{Name: minecraftServer.Name, Namespace: minecraftServer.Namespace}, foundStatefulSet)
	if err != nil && !errors.IsNotFound(err) {
		return ctrl.Result{}, err
	}
	//Resource does not exist so we create a new one
	if errors.IsNotFound(err) {
		ss, err := r.statefulSetForMinecraft(minecraftServer)
		if err != nil {
			return ctrl.Result{}, err
		}
		err = r.Create(ctx, ss)
		if err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	} else if err == nil {
		// Resource does exist so we check whether it needs an update
		container := &foundStatefulSet.Spec.Template.Spec.Containers[0]
		expectedCpu := resource.MustParse(minecraftServer.Spec.CPU)
		expectedMemory := resource.MustParse(minecraftServer.Spec.Memory)
		needsUpdate := false
		if container.Resources.Limits.Cpu().Cmp(expectedCpu) != 0 || container.Resources.Limits.Memory().Cmp(expectedMemory) != 0 {
			needsUpdate = true
			container.Resources.Limits[corev1.ResourceCPU] = expectedCpu
			container.Resources.Limits[corev1.ResourceMemory] = expectedMemory
			container.Resources.Requests[corev1.ResourceCPU] = expectedCpu
			container.Resources.Requests[corev1.ResourceMemory] = expectedMemory
		}
		//for i, env := range container.Env {
		//	if env.Name == "MEMORY" && env.Value != expectedJavaMemory {
		//		needsUpdate = true
		//		container.Env[i].Value = expectedJavaMemory
		//	}
		//}
		expectedEnv := buildEnvVars(minecraftServer)
		envChanged := false
		for _, expected := range expectedEnv {
			found := false
			for _, actual := range container.Env {
				if actual.Name == expected.Name {
					found = true
					if actual.Value != expected.Value {
						envChanged = true
					}
					break
				}
			}
			if !found {
				envChanged = true
				break
			}
		}
		if envChanged {
			needsUpdate = true
			container.Env = expectedEnv
		}
		if needsUpdate {
			err = r.Update(ctx, foundStatefulSet)
			if err != nil {
				return ctrl.Result{}, err
			}
			return ctrl.Result{}, nil
		}
	}

	//SERVICE LOGIC
	foundSvc := &corev1.Service{}
	err = r.Get(ctx, client.ObjectKey{Name: minecraftServer.Name + "-svc", Namespace: minecraftServer.Namespace}, foundSvc)
	if err != nil && !errors.IsNotFound(err) {
		return ctrl.Result{}, err
	}
	if errors.IsNotFound(err) {
		svc, err := r.serviceForMinecraft(minecraftServer)
		if err != nil {
			return ctrl.Result{}, err
		}
		err = r.Create(ctx, svc)
		if err != nil {
			return ctrl.Result{}, err
		}
		return ctrl.Result{}, nil
	}
	serverState := "Provisioning"
	if foundStatefulSet.Status.ReadyReplicas > 0 {
		serverState = "Running"
	}
	if minecraftServer.Status.State != serverState {
		minecraftServer.Status.State = serverState
		err := r.Status().Update(ctx, minecraftServer)
		if err != nil {
			return ctrl.Result{}, err
		}
	}
	return ctrl.Result{}, nil
}

func (r *MinecraftServerReconciler) statefulSetForMinecraft(m *appsv1alpha1.MinecraftServer) (*appsv1.StatefulSet, error) {
	ls := map[string]string{"app": "minecraft", "minecraft_cr": m.Name}
	ss := &appsv1.StatefulSet{
		ObjectMeta: metav1.ObjectMeta{
			Name:      m.Name,
			Namespace: m.Namespace,
		},
		Spec: appsv1.StatefulSetSpec{
			Replicas: int32Ptr(1),
			Selector: &metav1.LabelSelector{
				MatchLabels: ls,
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: ls,
				},
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{{
						Name:  "minecraft",
						Image: "itzg/minecraft-server",
						VolumeMounts: []corev1.VolumeMount{{
							Name:      "minecraft-data",
							MountPath: "/data",
						}},
						Ports: []corev1.ContainerPort{{
							ContainerPort: 25565,
							Name:          "minecraft",
						}},
						Env: buildEnvVars(m),
						Resources: corev1.ResourceRequirements{
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse(m.Spec.CPU),
								corev1.ResourceMemory: resource.MustParse(m.Spec.Memory),
							},
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse(m.Spec.CPU),
								corev1.ResourceMemory: resource.MustParse(m.Spec.Memory),
							},
						},
					}},
				},
			},
			VolumeClaimTemplates: []corev1.PersistentVolumeClaim{{
				ObjectMeta: metav1.ObjectMeta{
					Name: "minecraft-data",
				},
				Spec: corev1.PersistentVolumeClaimSpec{
					AccessModes: []corev1.PersistentVolumeAccessMode{
						corev1.ReadWriteOnce,
					},
					Resources: corev1.VolumeResourceRequirements{
						Requests: corev1.ResourceList{
							corev1.ResourceStorage: resource.MustParse("10Gi"),
						},
					},
				},
			}},
		},
	}
	err := ctrl.SetControllerReference(m, ss, r.Scheme)
	if err != nil {
		return nil, err
	}
	return ss, nil
}

func (r *MinecraftServerReconciler) serviceForMinecraft(m *appsv1alpha1.MinecraftServer) (*corev1.Service, error) {
	ls := map[string]string{"app": "minecraft", "minecraft_cr": m.Name}
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      m.Name + "-svc",
			Namespace: m.Namespace,
		},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeNodePort,
			Selector: ls,
			Ports: []corev1.ServicePort{{
				Port: 25565,
				Name: "minecraft",
			}},
		},
	}
	err := ctrl.SetControllerReference(m, svc, r.Scheme)
	if err != nil {
		return nil, err
	}
	return svc, nil
}

func (r *MinecraftServerReconciler) SetupWithManager(mgr ctrl.Manager) error {
	return ctrl.NewControllerManagedBy(mgr).
		For(&appsv1alpha1.MinecraftServer{}).
		Owns(&appsv1.StatefulSet{}).
		Owns(&corev1.Service{}).
		Named("minecraftserver").
		Complete(r)
}

func int32Ptr(i int32) *int32 {
	return &i
}

func calculateJavaMemory(limit string) string {
	q, err := resource.ParseQuantity(limit)
	if err != nil {
		return "1M"
	}
	totalMB := q.Value() / (1024 * 1024)
	javaMB := totalMB - 512
	if javaMB < 512 {
		javaMB = 512
	}
	return fmt.Sprintf("%dM", javaMB)
}

func buildEnvVars(m *appsv1alpha1.MinecraftServer) []corev1.EnvVar {
	env := []corev1.EnvVar{
		{Name: "EULA", Value: "TRUE"},
		{Name: "MEMORY", Value: calculateJavaMemory(m.Spec.Memory)},
	}
	if m.Spec.ModsEnabled {
		env = append(env, corev1.EnvVar{Name: "TYPE", Value: "FORGE"})
		// Case 1: Whole .zip modpack
		if m.Spec.ModpackUrl != "" {
			env = append(env, corev1.EnvVar{Name: "MODPACK", Value: m.Spec.ModpackUrl})
		}
		// Case 2: Adding single mods
		if len(m.Spec.AdditionalMods) > 0 {
			modsList := strings.Join(m.Spec.AdditionalMods, ",")
			env = append(env, corev1.EnvVar{Name: "MODS", Value: modsList})
		}
	}
	// Server properties
	for key, value := range m.Spec.ServerProperties {
		env = append(env, corev1.EnvVar{Name: key, Value: value})
	}
	return env
}

// Not safe, needs too much rights, use Lifecycle.PreStop hook to improve sec, basically made that way to see how it is done bare
func (r *MinecraftServerReconciler) runRconSave(ctx context.Context, m *appsv1alpha1.MinecraftServer) error {
	log := logf.FromContext(ctx)
	podList := &corev1.PodList{}
	err := r.List(ctx, podList, client.InNamespace(m.Namespace), client.MatchingLabels{"app": "minecraft", "minecraft_cr": m.Name})
	if err != nil {
		return err
	}
	if len(podList.Items) == 0 {
		log.Info("No minecraft server pods found")
		return nil
	}
	pod := podList.Items[0]
	if pod.Status.Phase != corev1.PodRunning {
		log.Info("Pod not running")
		return nil
	}
	cfg, err := ctrl.GetConfig()
	if err != nil {
		return err
	}
	clientset, err := kubernetes.NewForConfig(cfg)
	if err != nil {
		return err
	}
	req := clientset.CoreV1().RESTClient().Post().
		Resource("pods").
		Name(pod.Name).
		Namespace(pod.Namespace).
		SubResource("exec").
		VersionedParams(&corev1.PodExecOptions{
			Container: "minecraft",
			Command:   []string{"rcon-cli", "save-all"},
			Stdout:    true,
			Stderr:    true,
		}, scheme.ParameterCodec)

	exec, err := remotecommand.NewSPDYExecutor(cfg, "POST", req.URL())
	if err != nil {
		return err
	}
	var stdout, stderr bytes.Buffer
	err = exec.StreamWithContext(ctx, remotecommand.StreamOptions{
		Stdout: &stdout,
		Stderr: &stderr,
	})
	log.Info("rcon-cli output", "stdout", stdout.String(), "stderr", stderr.String())
	return err
}
