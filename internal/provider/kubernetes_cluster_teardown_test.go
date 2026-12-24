package provider

import (
	"strings"
	"testing"

	"github.com/devopsteamio/terraform-provider-cloudops/internal/client"
)

// A reset that does not finish keeps the cluster record as "failed".
// The teardown wait must stop there with the backend's reason, not poll to the
// timeout and not go on to delete the record (which the backend now refuses).
func TestK8sTeardownStateEndsOnAFailedReset(t *testing.T) {
	msg := "Destroy did not finish: the reset ended 'failed'. Kubernetes may still be on hp-01"
	st, err := k8sTeardownState(&client.KubernetesCluster{Status: "failed", StatusMessage: &msg})
	if err == nil {
		t.Fatal("a failed teardown must end the wait with an error")
	}
	if st.Done {
		t.Fatal("a failed teardown is not done")
	}
	if !strings.Contains(err.Error(), "hp-01") || !strings.Contains(err.Error(), "record was kept") {
		t.Fatalf("the error must carry the backend's reason, got %q", err)
	}
}

func TestK8sTeardownStateKeepsWaitingWhileDestroying(t *testing.T) {
	st, err := k8sTeardownState(&client.KubernetesCluster{Status: "destroying"})
	if err != nil || st.Done {
		t.Fatalf("destroying must keep the wait going, got done=%v err=%v", st.Done, err)
	}
}

func TestK8sTeardownStateDoneWhenDestroyed(t *testing.T) {
	st, err := k8sTeardownState(&client.KubernetesCluster{Status: "destroyed"})
	if err != nil || !st.Done {
		t.Fatalf("destroyed ends the wait, got done=%v err=%v", st.Done, err)
	}
}
