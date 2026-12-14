package k8s

import (
	"context"
	"errors"
	"testing"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func withFakeClient(t *testing.T, objects ...runtime.Object) *fake.Clientset {
	t.Helper()
	prev := classicalClientSet
	fc := fake.NewClientset(objects...)
	classicalClientSet = fc
	t.Cleanup(func() {
		classicalClientSet = prev
	})
	return fc
}

func TestCreateMinimalDeployment(t *testing.T) {
	fc := withFakeClient(t)

	spec := &CreateWorkloadSpec{
		Kind:     "deploy",
		Name:     "web-app",
		Image:    "ghcr.io/datewu/web:v1.0.0",
		Replicas: 1,
		Owner:    "datewu",
		Env: []EnvVar{
			{Name: "PORT", Value: "8080"},
			{Name: "SECRET_KEY", Value: "valueFrom(secretKeyRef:app-sec:key)"},
			{Name: "", Value: "ignored"},
		},
	}

	if err := spec.Create(context.Background()); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	d, err := fc.AppsV1().Deployments("wu").Get(context.Background(), "web-app", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected deployment in namespace wu: %v", err)
	}
	if *d.Spec.Replicas != 1 {
		t.Errorf("replicas = %d, want 1", *d.Spec.Replicas)
	}
	if d.Labels["image-user"] != "datewu" {
		t.Errorf("image-user label = %q, want datewu", d.Labels["image-user"])
	}
	if d.Labels["app"] != "web-app" || d.Spec.Selector.MatchLabels["app"] != "web-app" || d.Spec.Template.Labels["app"] != "web-app" {
		t.Errorf("unexpected app labels/selector: %v / %v / %v", d.Labels, d.Spec.Selector.MatchLabels, d.Spec.Template.Labels)
	}
	if len(d.Spec.Template.Spec.Containers) != 1 {
		t.Fatalf("containers count = %d, want 1", len(d.Spec.Template.Spec.Containers))
	}
	c := d.Spec.Template.Spec.Containers[0]
	if c.Name != "web-app" {
		t.Errorf("container name = %q, want web-app", c.Name)
	}
	if c.Image != "ghcr.io/datewu/web:v1.0.0" {
		t.Errorf("image = %q, want ghcr.io/datewu/web:v1.0.0", c.Image)
	}
	if len(c.Env) != 2 {
		t.Fatalf("env len = %d, want 2", len(c.Env))
	}
	if c.Env[0].Name != "PORT" || c.Env[0].Value != "8080" {
		t.Errorf("env[0] = %+v, want PORT=8080", c.Env[0])
	}
	if c.Env[1].ValueFrom == nil || c.Env[1].ValueFrom.SecretKeyRef == nil || c.Env[1].ValueFrom.SecretKeyRef.Name != "app-sec" {
		t.Errorf("env[1] ValueFrom not parsed properly: %+v", c.Env[1])
	}
}

func TestCreateAdvancedStatefulSetWithServiceIngressAndVolumes(t *testing.T) {
	existingPVC := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{Name: "shared-cache", Namespace: "custom-ns"},
	}
	fc := withFakeClient(t, existingPVC)

	spec := &CreateWorkloadSpec{
		Ns:              "custom-ns",
		Kind:            "sts",
		Name:            "torrent",
		ContainerName:   "torrent-worker",
		Image:           "ghcr.io/datewu/zhongzi:v0.8.0",
		ImagePullPolicy: "Always",
		Replicas:        2,
		CPULimit:        "800m",
		MemoryLimit:     "1Gi",
		Owner:           "datewu",
		Service: ServiceSpec{
			Enabled:       true,
			Name:          "torrent-dl",
			ContainerPort: 8080,
			ServicePort:   80,
			PortName:      "api",
			Protocol:      "TCP",
		},
		Ingress: IngressSpec{
			Enabled:    true,
			Domain:     "dl.deoops.com",
			ManagedCDN: true,
		},
		Volumes: []VolumeMountSpec{
			{
				ClaimName:   "downloads",
				MountPath:   "/data",
				StorageSize: "50Gi",
				Existing:    false,
			},
			{
				ClaimName: "shared-cache",
				MountPath: "/cache",
				Existing:  true,
			},
		},
	}

	if err := spec.Create(context.Background()); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	sts, err := fc.AppsV1().StatefulSets("custom-ns").Get(context.Background(), "torrent", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected statefulset: %v", err)
	}
	if sts.Spec.ServiceName != "torrent-dl" {
		t.Errorf("sts ServiceName = %q, want torrent-dl", sts.Spec.ServiceName)
	}
	if *sts.Spec.Replicas != 2 {
		t.Errorf("sts replicas = %d, want 2", *sts.Spec.Replicas)
	}
	c := sts.Spec.Template.Spec.Containers[0]
	if c.Name != "torrent-worker" {
		t.Errorf("container name = %q, want torrent-worker", c.Name)
	}
	if c.ImagePullPolicy != corev1.PullAlways {
		t.Errorf("pull policy = %q, want Always", c.ImagePullPolicy)
	}
	if len(c.Ports) != 1 || c.Ports[0].ContainerPort != 8080 || c.Ports[0].Name != "api" {
		t.Errorf("unexpected container ports: %+v", c.Ports)
	}
	if gotCPU := c.Resources.Limits[corev1.ResourceCPU]; gotCPU.Cmp(resource.MustParse("800m")) != 0 {
		t.Errorf("cpu limit = %v, want 800m", gotCPU)
	}
	if len(c.VolumeMounts) != 2 || c.VolumeMounts[0].MountPath != "/data" || c.VolumeMounts[1].MountPath != "/cache" {
		t.Errorf("unexpected volume mounts: %+v", c.VolumeMounts)
	}
	if len(sts.Spec.Template.Spec.Volumes) != 2 {
		t.Fatalf("volumes count = %d, want 2", len(sts.Spec.Template.Spec.Volumes))
	}

	// Verify new PVC was created with microk8s-hostpath
	pvc, err := fc.CoreV1().PersistentVolumeClaims("custom-ns").Get(context.Background(), "downloads", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected downloads PVC to be created: %v", err)
	}
	if pvc.Spec.StorageClassName == nil || *pvc.Spec.StorageClassName != DefaultStorageClass {
		t.Errorf("pvc storageClassName = %v, want %q", pvc.Spec.StorageClassName, DefaultStorageClass)
	}
	if gotSize := pvc.Spec.Resources.Requests[corev1.ResourceStorage]; gotSize.Cmp(resource.MustParse("50Gi")) != 0 {
		t.Errorf("pvc size = %v, want 50Gi", gotSize)
	}

	// Verify Service
	svc, err := fc.CoreV1().Services("custom-ns").Get(context.Background(), "torrent-dl", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected service torrent-dl: %v", err)
	}
	if svc.Spec.Selector["app"] != "torrent" {
		t.Errorf("service selector = %v, want app=torrent", svc.Spec.Selector)
	}
	if len(svc.Spec.Ports) != 1 || svc.Spec.Ports[0].Port != 80 || svc.Spec.Ports[0].TargetPort.StrVal != "api" {
		t.Errorf("unexpected service ports: %+v", svc.Spec.Ports)
	}

	// Verify Ingress
	ing, err := fc.NetworkingV1().Ingresses("custom-ns").Get(context.Background(), "torrent-dl", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected ingress torrent-dl: %v", err)
	}
	if ing.Labels["ingress-user"] != "datewu" {
		t.Errorf("ingress-user label = %q, want datewu", ing.Labels["ingress-user"])
	}
	if ing.Annotations["cert-manager.io/cluster-issuer"] != DefaultClusterIssuer {
		t.Errorf("ingress cluster-issuer annotation = %q, want %q", ing.Annotations["cert-manager.io/cluster-issuer"], DefaultClusterIssuer)
	}
	if ing.Spec.IngressClassName == nil || *ing.Spec.IngressClassName != DefaultIngressClass {
		t.Errorf("ingressClassName = %v, want %q", ing.Spec.IngressClassName, DefaultIngressClass)
	}
	if len(ing.Spec.TLS) != 1 || ing.Spec.TLS[0].SecretName != "dl.deoops.com.tls" {
		t.Errorf("unexpected TLS config: %+v", ing.Spec.TLS)
	}
	if ing.Spec.Rules[0].Host != "dl.deoops.com" {
		t.Errorf("ingress host = %q, want dl.deoops.com", ing.Spec.Rules[0].Host)
	}
}

func TestCreateIngressWithoutManagedCDN(t *testing.T) {
	fc := withFakeClient(t)

	spec := &CreateWorkloadSpec{
		Kind:     "deploy",
		Name:     "blog",
		Image:    "nginx:latest",
		Replicas: 1,
		Owner:    "datewu",
		Service: ServiceSpec{
			Enabled:       true,
			ContainerPort: 8080,
		},
		Ingress: IngressSpec{
			Enabled: true,
			Domain:  "blog.deoops.com",
		},
	}

	if err := spec.Create(context.Background()); err != nil {
		t.Fatalf("Create returned error: %v", err)
	}

	ing, err := fc.NetworkingV1().Ingresses("wu").Get(context.Background(), "blog", metav1.GetOptions{})
	if err != nil {
		t.Fatalf("expected ingress blog: %v", err)
	}
	if _, ok := ing.Labels["ingress-user"]; ok {
		t.Errorf("ingress-user label = %q, want absent without Managed CDN", ing.Labels["ingress-user"])
	}
	if ing.Labels["app"] != "blog" {
		t.Errorf("app label = %q, want blog", ing.Labels["app"])
	}
}

func TestCreateValidationErrors(t *testing.T) {
	withFakeClient(t)

	base := func() CreateWorkloadSpec {
		return CreateWorkloadSpec{
			Kind:     "deploy",
			Name:     "web",
			Image:    "nginx:latest",
			Replicas: 1,
			Owner:    "datewu",
		}
	}

	cases := []struct {
		name  string
		mutFn func(*CreateWorkloadSpec)
	}{
		{"invalid kind", func(s *CreateWorkloadSpec) { s.Kind = "pod" }},
		{"empty name", func(s *CreateWorkloadSpec) { s.Name = "" }},
		{"invalid name", func(s *CreateWorkloadSpec) { s.Name = "Bad_Name" }},
		{"empty image", func(s *CreateWorkloadSpec) { s.Image = "   " }},
		{"negative replicas", func(s *CreateWorkloadSpec) { s.Replicas = -1 }},
		{"empty owner", func(s *CreateWorkloadSpec) { s.Owner = "" }},
		{"invalid cpu limit", func(s *CreateWorkloadSpec) { s.CPULimit = "not-qty" }},
		{"ingress without service", func(s *CreateWorkloadSpec) {
			s.Ingress = IngressSpec{Enabled: true, Domain: "a.deoops.com"}
		}},
		{"service invalid port", func(s *CreateWorkloadSpec) {
			s.Service = ServiceSpec{Enabled: true, ContainerPort: 0}
		}},
		{"ingress invalid domain", func(s *CreateWorkloadSpec) {
			s.Service = ServiceSpec{Enabled: true, ContainerPort: 8080}
			s.Ingress = IngressSpec{Enabled: true, Domain: "http://a.deoops.com"}
		}},
		{"volume mount without leading slash", func(s *CreateWorkloadSpec) {
			s.Volumes = []VolumeMountSpec{{ClaimName: "data", MountPath: "data", StorageSize: "1Gi"}}
		}},
		{"new pvc missing size", func(s *CreateWorkloadSpec) {
			s.Volumes = []VolumeMountSpec{{ClaimName: "data", MountPath: "/data"}}
		}},
		{"duplicate mount paths", func(s *CreateWorkloadSpec) {
			s.Volumes = []VolumeMountSpec{
				{ClaimName: "v1", MountPath: "/data", StorageSize: "1Gi"},
				{ClaimName: "v2", MountPath: "/data", StorageSize: "1Gi"},
			}
		}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			spec := base()
			tc.mutFn(&spec)
			err := spec.Create(context.Background())
			if !errors.Is(err, ErrValidation) {
				t.Fatalf("got err = %v, want ErrValidation", err)
			}
		})
	}
}

func TestCreatePreflightAndRollback(t *testing.T) {
	t.Run("missing existing PVC fails before creating workload", func(t *testing.T) {
		fc := withFakeClient(t)
		spec := &CreateWorkloadSpec{
			Kind:     "deploy",
			Name:     "web",
			Image:    "nginx:latest",
			Replicas: 1,
			Owner:    "datewu",
			Volumes: []VolumeMountSpec{
				{ClaimName: "missing-pvc", MountPath: "/data", Existing: true},
			},
		}
		err := spec.Create(context.Background())
		if !errors.Is(err, ErrValidation) {
			t.Fatalf("got err = %v, want ErrValidation", err)
		}
		deploys, _ := fc.AppsV1().Deployments("wu").List(context.Background(), metav1.ListOptions{})
		if len(deploys.Items) != 0 {
			t.Errorf("expected no deployments created, got %d", len(deploys.Items))
		}
	})

	t.Run("duplicate new PVC fails with AlreadyExists", func(t *testing.T) {
		withFakeClient(t, &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "data", Namespace: "wu"},
		})
		spec := &CreateWorkloadSpec{
			Kind:     "deploy",
			Name:     "web",
			Image:    "nginx:latest",
			Replicas: 1,
			Owner:    "datewu",
			Volumes: []VolumeMountSpec{
				{ClaimName: "data", MountPath: "/data", StorageSize: "1Gi"},
			},
		}
		err := spec.Create(context.Background())
		if !apierrors.IsAlreadyExists(err) {
			t.Fatalf("got err = %v, want AlreadyExists", err)
		}
	})

	t.Run("service creation failure rolls back PVC and deployment", func(t *testing.T) {
		fc := withFakeClient(t)
		fc.PrependReactor("create", "services", func(action k8stesting.Action) (bool, runtime.Object, error) {
			return true, nil, errors.New("injected service failure")
		})
		spec := &CreateWorkloadSpec{
			Kind:     "deploy",
			Name:     "web",
			Image:    "nginx:latest",
			Replicas: 1,
			Owner:    "datewu",
			Service:  ServiceSpec{Enabled: true, ContainerPort: 8080},
			Volumes:  []VolumeMountSpec{{ClaimName: "data", MountPath: "/data", StorageSize: "1Gi"}},
		}
		err := spec.Create(context.Background())
		if err == nil {
			t.Fatal("expected error from injected service failure")
		}
		if deploys, _ := fc.AppsV1().Deployments("wu").List(context.Background(), metav1.ListOptions{}); len(deploys.Items) != 0 {
			t.Errorf("expected deployment rollback, still found %d", len(deploys.Items))
		}
		if pvcs, _ := fc.CoreV1().PersistentVolumeClaims("wu").List(context.Background(), metav1.ListOptions{}); len(pvcs.Items) != 0 {
			t.Errorf("expected PVC rollback, still found %d", len(pvcs.Items))
		}
	})
}
