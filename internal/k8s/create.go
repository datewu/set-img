package k8s

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/datewu/gtea/jsonlog"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/validation"
)

const (
	// DefaultNamespace is the default Kubernetes namespace for new workloads.
	DefaultNamespace = "wu"
	// DefaultStorageClass is the microk8s hostpath StorageClass name.
	DefaultStorageClass = "microk8s-hostpath"
	// DefaultServicePort is the default external Service port.
	DefaultServicePort int32 = 80
	// DefaultIngressClass is the microk8s IngressClass name.
	DefaultIngressClass = "public"
	// DefaultClusterIssuer is the cert-manager ClusterIssuer annotation value.
	DefaultClusterIssuer = "letsencrypt"
)

// ErrValidation indicates invalid caller-supplied workload creation parameters.
var ErrValidation = errors.New("validation error")

type validationError struct {
	msg string
}

func (e validationError) Error() string { return e.msg }
func (e validationError) Unwrap() error { return ErrValidation }

func newValidationErr(format string, args ...any) error {
	return validationError{msg: fmt.Sprintf(format, args...)}
}

// VolumeMountSpec describes a PersistentVolumeClaim and its container mount path.
type VolumeMountSpec struct {
	Name        string
	ClaimName   string
	MountPath   string
	StorageSize string
	Existing    bool
}

// ServiceSpec describes an optional ClusterIP Service exposing the workload.
type ServiceSpec struct {
	Enabled       bool
	Name          string
	ContainerPort int32
	ServicePort   int32
	PortName      string
	Protocol      string
}

// IngressSpec describes an optional microk8s TLS Ingress routing to the Service.
type IngressSpec struct {
	Enabled bool
	Domain  string
	// ManagedCDN adds the ingress-user label that lists the Ingress in the
	// landing page's Update CDN selector.
	ManagedCDN bool
}

// CreateWorkloadSpec holds parameters for creating a Deployment or StatefulSet
// along with optional Service, Ingress, and PersistentVolumeClaims.
type CreateWorkloadSpec struct {
	Ns              string
	Kind            string // "deploy" or "sts"
	Name            string
	ContainerName   string
	Image           string
	ImagePullPolicy string
	Replicas        int32
	Env             []EnvVar
	CPULimit        string
	MemoryLimit     string
	Service         ServiceSpec
	Ingress         IngressSpec
	Volumes         []VolumeMountSpec
	Owner           string
}

type normalizedResources struct {
	limits       corev1.ResourceList
	pvcSizes     map[string]resource.Quantity
	pullPolicy   corev1.PullPolicy
	svcProtocol  corev1.Protocol
	parsedEnv    []corev1.EnvVar
	workloadMeta metav1.ObjectMeta
}

func (s *CreateWorkloadSpec) normalizeAndValidate() (*normalizedResources, error) {
	s.Ns = strings.TrimSpace(s.Ns)
	if s.Ns == "" {
		s.Ns = DefaultNamespace
	}
	if errs := validation.IsDNS1123Label(s.Ns); len(errs) > 0 {
		return nil, newValidationErr("invalid namespace %q: %s", s.Ns, errs[0])
	}

	s.Kind = strings.TrimSpace(s.Kind)
	if s.Kind != "deploy" && s.Kind != "sts" {
		return nil, newValidationErr("kind must be deploy or sts")
	}

	s.Name = strings.TrimSpace(s.Name)
	if s.Name == "" {
		return nil, newValidationErr("name is required")
	}
	if errs := validation.IsDNS1123Label(s.Name); len(errs) > 0 {
		return nil, newValidationErr("invalid name %q: %s", s.Name, errs[0])
	}

	s.ContainerName = strings.TrimSpace(s.ContainerName)
	if s.ContainerName == "" {
		s.ContainerName = s.Name
	} else if errs := validation.IsDNS1123Label(s.ContainerName); len(errs) > 0 {
		return nil, newValidationErr("invalid container name %q: %s", s.ContainerName, errs[0])
	}

	s.Image = strings.TrimSpace(s.Image)
	if s.Image == "" {
		return nil, newValidationErr("image is required")
	}
	if strings.ContainsAny(s.Image, " \t\n\r") {
		return nil, newValidationErr("image must not contain whitespace")
	}

	if s.Replicas < 0 {
		return nil, newValidationErr("replicas must be a non-negative integer")
	}

	s.Owner = strings.TrimSpace(s.Owner)
	if s.Owner == "" {
		return nil, newValidationErr("owner is required")
	}

	s.ImagePullPolicy = strings.TrimSpace(s.ImagePullPolicy)
	var pullPolicy corev1.PullPolicy
	switch s.ImagePullPolicy {
	case "":
	case string(corev1.PullAlways), string(corev1.PullIfNotPresent), string(corev1.PullNever):
		pullPolicy = corev1.PullPolicy(s.ImagePullPolicy)
	default:
		return nil, newValidationErr("invalid image pull policy %q", s.ImagePullPolicy)
	}

	limits, err := parseResourceLimits(s.CPULimit, s.MemoryLimit)
	if err != nil {
		return nil, err
	}

	proto, err := s.validateServiceAndIngress()
	if err != nil {
		return nil, err
	}

	pvcSizes, err := s.validateVolumes()
	if err != nil {
		return nil, err
	}

	var parsedEnv []corev1.EnvVar
	for _, ev := range s.Env {
		key := strings.TrimSpace(ev.Name)
		if key == "" {
			continue
		}
		parsedEnv = append(parsedEnv, ParseEnvVarValue(key, ev.Value, nil))
	}

	meta := metav1.ObjectMeta{
		Name:      s.Name,
		Namespace: s.Ns,
		Labels: map[string]string{
			"app":        s.Name,
			"image-user": s.Owner,
		},
	}

	return &normalizedResources{
		limits:       limits,
		pvcSizes:     pvcSizes,
		pullPolicy:   pullPolicy,
		svcProtocol:  proto,
		parsedEnv:    parsedEnv,
		workloadMeta: meta,
	}, nil
}

func parseResourceLimits(cpuStr, memStr string) (corev1.ResourceList, error) {
	limits := corev1.ResourceList{}
	cpuStr = strings.TrimSpace(cpuStr)
	if cpuStr != "" {
		qty, err := resource.ParseQuantity(cpuStr)
		if err != nil || qty.Sign() <= 0 {
			return nil, newValidationErr("invalid cpu limit %q", cpuStr)
		}
		limits[corev1.ResourceCPU] = qty
	}
	memStr = strings.TrimSpace(memStr)
	if memStr != "" {
		qty, err := resource.ParseQuantity(memStr)
		if err != nil || qty.Sign() <= 0 {
			return nil, newValidationErr("invalid memory limit %q", memStr)
		}
		limits[corev1.ResourceMemory] = qty
	}
	if len(limits) == 0 {
		return nil, nil
	}
	return limits, nil
}

func (s *CreateWorkloadSpec) validateServiceAndIngress() (corev1.Protocol, error) {
	if s.Ingress.Enabled && !s.Service.Enabled {
		return "", newValidationErr("service must be enabled when ingress is enabled")
	}

	var proto corev1.Protocol
	if s.Service.Enabled {
		s.Service.Name = strings.TrimSpace(s.Service.Name)
		if s.Service.Name == "" {
			s.Service.Name = s.Name
		}
		if errs := validation.IsDNS1123Label(s.Service.Name); len(errs) > 0 {
			return "", newValidationErr("invalid service name %q: %s", s.Service.Name, errs[0])
		}
		if s.Service.ContainerPort < 1 || s.Service.ContainerPort > 65535 {
			return "", newValidationErr("container port must be between 1 and 65535")
		}
		if s.Service.ServicePort == 0 {
			s.Service.ServicePort = DefaultServicePort
		}
		if s.Service.ServicePort < 1 || s.Service.ServicePort > 65535 {
			return "", newValidationErr("service port must be between 1 and 65535")
		}
		s.Service.PortName = strings.TrimSpace(s.Service.PortName)
		if s.Service.PortName == "" {
			s.Service.PortName = "http"
		}
		if errs := validation.IsValidPortName(s.Service.PortName); len(errs) > 0 {
			return "", newValidationErr("invalid port name %q: %s", s.Service.PortName, errs[0])
		}
		s.Service.Protocol = strings.ToUpper(strings.TrimSpace(s.Service.Protocol))
		switch s.Service.Protocol {
		case "", "TCP":
			s.Service.Protocol = "TCP"
			proto = corev1.ProtocolTCP
		case "UDP":
			proto = corev1.ProtocolUDP
		default:
			return "", newValidationErr("service protocol must be TCP or UDP")
		}
	}

	if s.Ingress.Enabled {
		s.Ingress.Domain = strings.ToLower(strings.TrimSpace(s.Ingress.Domain))
		if s.Ingress.Domain == "" {
			return "", newValidationErr("ingress domain is required")
		}
		if errs := validation.IsDNS1123Subdomain(s.Ingress.Domain); len(errs) > 0 || !strings.Contains(s.Ingress.Domain, ".") {
			return "", newValidationErr("invalid ingress domain %q (expected e.g. app.deoops.com)", s.Ingress.Domain)
		}
	}

	return proto, nil
}

func (s *CreateWorkloadSpec) validateVolumes() (map[string]resource.Quantity, error) {
	if len(s.Volumes) == 0 {
		return nil, nil
	}
	pvcSizes := make(map[string]resource.Quantity)
	seenNames := make(map[string]struct{}, len(s.Volumes))
	seenMounts := make(map[string]struct{}, len(s.Volumes))
	seenNewClaims := make(map[string]struct{})

	for i := range s.Volumes {
		v := &s.Volumes[i]
		v.ClaimName = strings.TrimSpace(v.ClaimName)
		v.MountPath = strings.TrimSpace(v.MountPath)
		v.Name = strings.TrimSpace(v.Name)
		v.StorageSize = strings.TrimSpace(v.StorageSize)

		if v.ClaimName == "" {
			return nil, newValidationErr("volume %d: PVC name is required", i+1)
		}
		if errs := validation.IsDNS1123Subdomain(v.ClaimName); len(errs) > 0 {
			return nil, newValidationErr("invalid PVC name %q: %s", v.ClaimName, errs[0])
		}
		if v.MountPath == "" || !strings.HasPrefix(v.MountPath, "/") {
			return nil, newValidationErr("volume %q: mount path must start with /", v.ClaimName)
		}
		if v.Name == "" {
			v.Name = strings.ReplaceAll(v.ClaimName, ".", "-")
		}
		if errs := validation.IsDNS1123Label(v.Name); len(errs) > 0 {
			return nil, newValidationErr("invalid volume name %q: %s", v.Name, errs[0])
		}
		if _, dup := seenNames[v.Name]; dup {
			return nil, newValidationErr("duplicate volume name %q", v.Name)
		}
		seenNames[v.Name] = struct{}{}

		if _, dup := seenMounts[v.MountPath]; dup {
			return nil, newValidationErr("duplicate mount path %q", v.MountPath)
		}
		seenMounts[v.MountPath] = struct{}{}

		if !v.Existing {
			if _, dup := seenNewClaims[v.ClaimName]; dup {
				return nil, newValidationErr("duplicate new PVC name %q", v.ClaimName)
			}
			seenNewClaims[v.ClaimName] = struct{}{}
			if v.StorageSize == "" {
				return nil, newValidationErr("volume %q: storage size is required for new PVC", v.ClaimName)
			}
			qty, err := resource.ParseQuantity(v.StorageSize)
			if err != nil || qty.Sign() <= 0 {
				return nil, newValidationErr("volume %q: invalid storage size %q", v.ClaimName, v.StorageSize)
			}
			pvcSizes[v.ClaimName] = qty
		}
	}
	return pvcSizes, nil
}

func (s *CreateWorkloadSpec) buildPodTemplate(nr *normalizedResources) corev1.PodTemplateSpec {
	container := corev1.Container{
		Name:            s.ContainerName,
		Image:           s.Image,
		ImagePullPolicy: nr.pullPolicy,
		Env:             nr.parsedEnv,
	}
	if s.Service.Enabled {
		container.Ports = []corev1.ContainerPort{
			{
				Name:          s.Service.PortName,
				ContainerPort: s.Service.ContainerPort,
				Protocol:      nr.svcProtocol,
			},
		}
	}
	if len(nr.limits) > 0 {
		container.Resources = corev1.ResourceRequirements{
			Limits: nr.limits,
		}
	}

	var volumes []corev1.Volume
	if len(s.Volumes) > 0 {
		mounts := make([]corev1.VolumeMount, len(s.Volumes))
		volumes = make([]corev1.Volume, len(s.Volumes))
		for i, v := range s.Volumes {
			mounts[i] = corev1.VolumeMount{
				Name:      v.Name,
				MountPath: v.MountPath,
			}
			volumes[i] = corev1.Volume{
				Name: v.Name,
				VolumeSource: corev1.VolumeSource{
					PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
						ClaimName: v.ClaimName,
					},
				},
			}
		}
		container.VolumeMounts = mounts
	}

	return corev1.PodTemplateSpec{
		ObjectMeta: metav1.ObjectMeta{
			Labels: map[string]string{
				"app": s.Name,
			},
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{container},
			Volumes:    volumes,
		},
	}
}

func (s *CreateWorkloadSpec) buildService(nr *normalizedResources) *corev1.Service {
	return &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      s.Service.Name,
			Namespace: s.Ns,
			Labels: map[string]string{
				"app":        s.Name,
				"image-user": s.Owner,
			},
		},
		Spec: corev1.ServiceSpec{
			Selector: map[string]string{
				"app": s.Name,
			},
			Ports: []corev1.ServicePort{
				{
					Name:       s.Service.PortName,
					Protocol:   nr.svcProtocol,
					Port:       s.Service.ServicePort,
					TargetPort: intstr.FromString(s.Service.PortName),
				},
			},
		},
	}
}

func (s *CreateWorkloadSpec) buildIngress() *networkingv1.Ingress {
	ingressClass := DefaultIngressClass
	pathType := networkingv1.PathTypePrefix
	labels := map[string]string{"app": s.Name}
	if s.Ingress.ManagedCDN {
		labels["ingress-user"] = s.Owner
	}
	return &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{
			Name:      s.Service.Name,
			Namespace: s.Ns,
			Labels:    labels,
			Annotations: map[string]string{
				"cert-manager.io/cluster-issuer": DefaultClusterIssuer,
			},
		},
		Spec: networkingv1.IngressSpec{
			IngressClassName: &ingressClass,
			Rules: []networkingv1.IngressRule{
				{
					Host: s.Ingress.Domain,
					IngressRuleValue: networkingv1.IngressRuleValue{
						HTTP: &networkingv1.HTTPIngressRuleValue{
							Paths: []networkingv1.HTTPIngressPath{
								{
									Path:     "/",
									PathType: &pathType,
									Backend: networkingv1.IngressBackend{
										Service: &networkingv1.IngressServiceBackend{
											Name: s.Service.Name,
											Port: networkingv1.ServiceBackendPort{
												Number: s.Service.ServicePort,
											},
										},
									},
								},
							},
						},
					},
				},
			},
			TLS: []networkingv1.IngressTLS{
				{
					Hosts:      []string{s.Ingress.Domain},
					SecretName: s.Ingress.Domain + ".tls",
				},
			},
		},
	}
}

func (s *CreateWorkloadSpec) preflightCheck(ctx context.Context) error {
	switch s.Kind {
	case "deploy":
		if _, err := classicalClientSet.AppsV1().Deployments(s.Ns).Get(ctx, s.Name, metav1.GetOptions{}); err == nil {
			return apierrors.NewAlreadyExists(schema.GroupResource{Group: "apps", Resource: "deployments"}, s.Name)
		} else if !apierrors.IsNotFound(err) {
			return err
		}
	case "sts":
		if _, err := classicalClientSet.AppsV1().StatefulSets(s.Ns).Get(ctx, s.Name, metav1.GetOptions{}); err == nil {
			return apierrors.NewAlreadyExists(schema.GroupResource{Group: "apps", Resource: "statefulsets"}, s.Name)
		} else if !apierrors.IsNotFound(err) {
			return err
		}
	}

	for _, v := range s.Volumes {
		_, err := classicalClientSet.CoreV1().PersistentVolumeClaims(s.Ns).Get(ctx, v.ClaimName, metav1.GetOptions{})
		if v.Existing {
			if err != nil {
				if apierrors.IsNotFound(err) {
					return newValidationErr("existing pvc %q not found in namespace %q", v.ClaimName, s.Ns)
				}
				return err
			}
			continue
		}
		if err == nil {
			return apierrors.NewAlreadyExists(schema.GroupResource{Resource: "persistentvolumeclaims"}, v.ClaimName)
		}
		if !apierrors.IsNotFound(err) {
			return err
		}
	}

	if s.Service.Enabled {
		if _, err := classicalClientSet.CoreV1().Services(s.Ns).Get(ctx, s.Service.Name, metav1.GetOptions{}); err == nil {
			return apierrors.NewAlreadyExists(schema.GroupResource{Resource: "services"}, s.Service.Name)
		} else if !apierrors.IsNotFound(err) {
			return err
		}
	}

	if s.Ingress.Enabled {
		if _, err := classicalClientSet.NetworkingV1().Ingresses(s.Ns).Get(ctx, s.Service.Name, metav1.GetOptions{}); err == nil {
			return apierrors.NewAlreadyExists(schema.GroupResource{Group: "networking.k8s.io", Resource: "ingresses"}, s.Service.Name)
		} else if !apierrors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

// Create validates the specification and creates the workload (Deployment or StatefulSet)
// along with any configured PVCs, Service, and Ingress. If a step fails after earlier
// resources were created, created resources are cleaned up on a best-effort basis.
func (s *CreateWorkloadSpec) Create(ctx context.Context) error {
	nr, err := s.normalizeAndValidate()
	if err != nil {
		return err
	}
	if classicalClientSet == nil {
		return errors.New("kubernetes client is not initialized")
	}
	if err := s.preflightCheck(ctx); err != nil {
		return err
	}

	var rollbacks []func()
	rollback := func() {
		for i := len(rollbacks) - 1; i >= 0; i-- {
			rollbacks[i]()
		}
	}

	sc := DefaultStorageClass
	for _, v := range s.Volumes {
		if v.Existing {
			continue
		}
		pvc := &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{
				Name:      v.ClaimName,
				Namespace: s.Ns,
				Labels: map[string]string{
					"app":        s.Name,
					"image-user": s.Owner,
				},
			},
			Spec: corev1.PersistentVolumeClaimSpec{
				AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
				StorageClassName: &sc,
				Resources: corev1.VolumeResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceStorage: nr.pvcSizes[v.ClaimName],
					},
				},
			},
		}
		if _, err := classicalClientSet.CoreV1().PersistentVolumeClaims(s.Ns).Create(ctx, pvc, metav1.CreateOptions{}); err != nil {
			rollback()
			return err
		}
		claimName := v.ClaimName
		rollbacks = append(rollbacks, func() {
			if derr := classicalClientSet.CoreV1().PersistentVolumeClaims(s.Ns).Delete(context.Background(), claimName, metav1.DeleteOptions{}); derr != nil {
				jsonlog.Err(derr, map[string]any{"pvc": claimName, "msg": "rollback delete pvc failed"})
			}
		})
	}

	template := s.buildPodTemplate(nr)
	replicas := s.Replicas
	switch s.Kind {
	case "deploy":
		deploy := &appsv1.Deployment{
			ObjectMeta: nr.workloadMeta,
			Spec: appsv1.DeploymentSpec{
				Replicas: &replicas,
				Selector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": s.Name},
				},
				Template: template,
			},
		}
		if _, err := classicalClientSet.AppsV1().Deployments(s.Ns).Create(ctx, deploy, metav1.CreateOptions{}); err != nil {
			rollback()
			return err
		}
		rollbacks = append(rollbacks, func() {
			if derr := classicalClientSet.AppsV1().Deployments(s.Ns).Delete(context.Background(), s.Name, metav1.DeleteOptions{}); derr != nil {
				jsonlog.Err(derr, map[string]any{"deploy": s.Name, "msg": "rollback delete deploy failed"})
			}
		})
	case "sts":
		svcName := s.Name
		if s.Service.Enabled {
			svcName = s.Service.Name
		}
		sts := &appsv1.StatefulSet{
			ObjectMeta: nr.workloadMeta,
			Spec: appsv1.StatefulSetSpec{
				Replicas:    &replicas,
				ServiceName: svcName,
				Selector: &metav1.LabelSelector{
					MatchLabels: map[string]string{"app": s.Name},
				},
				Template: template,
			},
		}
		if _, err := classicalClientSet.AppsV1().StatefulSets(s.Ns).Create(ctx, sts, metav1.CreateOptions{}); err != nil {
			rollback()
			return err
		}
		rollbacks = append(rollbacks, func() {
			if derr := classicalClientSet.AppsV1().StatefulSets(s.Ns).Delete(context.Background(), s.Name, metav1.DeleteOptions{}); derr != nil {
				jsonlog.Err(derr, map[string]any{"sts": s.Name, "msg": "rollback delete sts failed"})
			}
		})
	}

	if s.Service.Enabled {
		svc := s.buildService(nr)
		if _, err := classicalClientSet.CoreV1().Services(s.Ns).Create(ctx, svc, metav1.CreateOptions{}); err != nil {
			rollback()
			return err
		}
		rollbacks = append(rollbacks, func() {
			if derr := classicalClientSet.CoreV1().Services(s.Ns).Delete(context.Background(), s.Service.Name, metav1.DeleteOptions{}); derr != nil {
				jsonlog.Err(derr, map[string]any{"service": s.Service.Name, "msg": "rollback delete service failed"})
			}
		})
	}

	if s.Ingress.Enabled {
		ing := s.buildIngress()
		if _, err := classicalClientSet.NetworkingV1().Ingresses(s.Ns).Create(ctx, ing, metav1.CreateOptions{}); err != nil {
			rollback()
			return err
		}
	}

	return nil
}
