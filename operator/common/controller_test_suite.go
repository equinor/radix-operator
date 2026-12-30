package common

import (
	"context"
	"fmt"
	"sync"
	"time"

	"github.com/equinor/radix-operator/pkg/apis/test"
	fakeradix "github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
	informers "github.com/equinor/radix-operator/pkg/client/informers/externalversions"
	kedafake "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned/fake"
	prometheusfake "github.com/prometheus-operator/prometheus-operator/pkg/client/versioned/fake"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/watch"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes/fake"
	toolscache "k8s.io/client-go/tools/cache"
	"k8s.io/client-go/tools/record"
	ctrlcache "sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/apiutil"
	secretproviderfake "sigs.k8s.io/secrets-store-csi-driver/pkg/client/clientset/versioned/fake"
)

type fakeDynamicCache struct {
	ctrlcache.Cache
	mu        sync.Mutex
	client    client.WithWatch
	informers map[schema.GroupVersionKind]toolscache.SharedIndexInformer
	started   bool
	startedCh chan struct{}
	stopCh    <-chan struct{}
}

// NewFakeDynamicCache builds a controller-runtime cache backed by a fake client.WithWatch
// so controller tests exercise real SharedIndexInformer event delivery.
func NewFakeDynamicCache(c client.WithWatch) ctrlcache.Cache {
	return &fakeDynamicCache{
		client:    c,
		informers: make(map[schema.GroupVersionKind]toolscache.SharedIndexInformer),
		startedCh: make(chan struct{}),
	}
}

func (f *fakeDynamicCache) Get(ctx context.Context, key client.ObjectKey, obj client.Object, opts ...client.GetOption) error {
	return f.client.Get(ctx, key, obj, opts...)
}

func (f *fakeDynamicCache) List(ctx context.Context, list client.ObjectList, opts ...client.ListOption) error {
	return f.client.List(ctx, list, opts...)
}

func (f *fakeDynamicCache) GetInformer(_ context.Context, obj client.Object, _ ...ctrlcache.InformerGetOption) (ctrlcache.Informer, error) {
	gvk, err := apiutil.GVKForObject(obj, f.client.Scheme())
	if err != nil {
		return nil, err
	}

	f.mu.Lock()
	defer f.mu.Unlock()

	if inf, ok := f.informers[gvk]; ok {
		return inf, nil
	}

	listGVK := schema.GroupVersionKind{Group: gvk.Group, Version: gvk.Version, Kind: gvk.Kind + "List"}
	newList := func() (client.ObjectList, error) {
		raw, err := f.client.Scheme().New(listGVK)
		if err != nil {
			return nil, err
		}
		list, ok := raw.(client.ObjectList)
		if !ok {
			return nil, fmt.Errorf("type %T for %s does not implement client.ObjectList", raw, listGVK)
		}
		return list, nil
	}

	lw := &toolscache.ListWatch{
		ListWithContextFunc: func(ctx context.Context, _ metav1.ListOptions) (runtime.Object, error) {
			list, err := newList()
			if err != nil {
				return nil, err
			}
			if err := f.client.List(ctx, list); err != nil {
				return nil, err
			}
			return list, nil
		},
		WatchFuncWithContext: func(ctx context.Context, opts metav1.ListOptions) (watch.Interface, error) {
			if opts.SendInitialEvents != nil && *opts.SendInitialEvents {
				return nil, apierrors.NewMethodNotSupported(schema.GroupResource{Group: gvk.Group, Resource: gvk.Kind}, "watchList")
			}
			list, err := newList()
			if err != nil {
				return nil, err
			}
			return f.client.Watch(ctx, list)
		},
	}

	inf := toolscache.NewSharedIndexInformer(lw, obj, 0, toolscache.Indexers{
		toolscache.NamespaceIndex: toolscache.MetaNamespaceIndexFunc,
	})
	f.informers[gvk] = inf
	if f.started {
		go inf.Run(f.stopCh)
	}
	return inf, nil
}

func (f *fakeDynamicCache) Start(ctx context.Context) error {
	f.mu.Lock()
	if !f.started {
		f.started = true
		f.stopCh = ctx.Done()
		for _, inf := range f.informers {
			go inf.Run(f.stopCh)
		}
		close(f.startedCh)
	}
	f.mu.Unlock()

	<-ctx.Done()
	return nil
}

func (f *fakeDynamicCache) WaitForCacheSync(ctx context.Context) bool {
	select {
	case <-f.startedCh:
	case <-ctx.Done():
		return false
	}

	f.mu.Lock()
	syncedFuncs := make([]toolscache.InformerSynced, 0, len(f.informers))
	for _, inf := range f.informers {
		syncedFuncs = append(syncedFuncs, inf.HasSynced)
	}
	f.mu.Unlock()

	return toolscache.WaitForCacheSync(ctx.Done(), syncedFuncs...)
}

// ControllerTestSuite Test suite
type ControllerTestSuite struct {
	suite.Suite
	KubeClient                *fake.Clientset
	RadixClient               *fakeradix.Clientset
	DynamicClient             client.Client
	DynamicCache              ctrlcache.Cache
	SecretProviderClient      *secretproviderfake.Clientset
	kedaClient                *kedafake.Clientset
	PromClient                *prometheusfake.Clientset
	EventRecorder             *record.FakeRecorder
	RadixInformerFactory      informers.SharedInformerFactory
	KubeInformerFactory       kubeinformers.SharedInformerFactory
	MockCtrl                  *gomock.Controller
	Handler                   *MockHandler
	Synced                    chan bool
	Ctx                       context.Context
	CtxCancel                 context.CancelFunc
	TestControllerSyncTimeout time.Duration
}

// SetupTest Set up the test suite
func (s *ControllerTestSuite) SetupTest() {
	s.KubeClient = fake.NewSimpleClientset()
	s.RadixClient = fakeradix.NewSimpleClientset() // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	s.DynamicClient = test.CreateClient()
	s.DynamicCache = NewFakeDynamicCache(s.DynamicClient.(client.WithWatch))
	s.kedaClient = kedafake.NewSimpleClientset()
	s.SecretProviderClient = secretproviderfake.NewSimpleClientset()
	s.PromClient = prometheusfake.NewSimpleClientset()
	s.EventRecorder = &record.FakeRecorder{}
	s.RadixInformerFactory = informers.NewSharedInformerFactory(s.RadixClient, 0)
	s.KubeInformerFactory = kubeinformers.NewSharedInformerFactory(s.KubeClient, 0)
	s.MockCtrl = gomock.NewController(s.T())
	s.Handler = NewMockHandler(s.MockCtrl)
	s.Synced = make(chan bool)
	s.Ctx, s.CtxCancel = context.WithCancel(context.Background())
	s.TestControllerSyncTimeout = 10 * time.Second
}

// TearDownTest Tear down the test suite
func (s *ControllerTestSuite) TearDownTest() {
	close(s.Synced)
	s.CtxCancel()
	s.MockCtrl.Finish()
}

// WaitForSynced Wait while Synced signal received or fail after TestControllerSyncTimeout
func (s *ControllerTestSuite) WaitForSynced(expectedOperation string) {
	timeout := time.NewTimer(s.TestControllerSyncTimeout)
	select {
	case <-s.Synced:
	case <-timeout.C:
		s.FailNow(fmt.Sprintf("Timeout waiting for %s", expectedOperation))
	}
}

// WaitForNotSynced Wait for Synced signal is not received during a second
func (s *ControllerTestSuite) WaitForNotSynced(failMessage string) {
	timeout := time.NewTimer(10 * time.Millisecond)
	select {
	case <-s.Synced:
		s.FailNow(failMessage)
	case <-timeout.C:
	}
}

// SyncedChannelCallback Callback to send a signal to the Synced
func (s *ControllerTestSuite) SyncedChannelCallback() func(ctx context.Context, namespace string, name string) error {
	return func(ctx context.Context, namespace, name string) error {
		s.Synced <- true
		return nil
	}
}
