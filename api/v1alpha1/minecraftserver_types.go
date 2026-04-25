package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type MinecraftServerSpec struct {
	Memory string `json:"memory"`
	CPU    string `json:"cpu"`
	// +optional
	ModsEnabled bool `json:"modsEnabled,omitempty"`
	// +optional
	ModpackUrl string `json:"modpackUrl,omitempty"`
	// +optional
	AdditionalMods []string `json:"additionalMods,omitempty"`
	// +optional
	ServerProperties map[string]string `json:"serverProperties,omitempty"`
}

type MinecraftServerStatus struct {
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
	// +optional
	State string `json:"state,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:printcolumn:name="State",type="string",JSONPath=".status.state",description="Server state"
// +kubebuilder:printcolumn:name="Memory",type="string",JSONPath=".spec.memory",description="RAM limit"
// +kubebuilder:printcolumn:name="CPU",type="string",JSONPath=".spec.cpu",description="CPU limit"

type MinecraftServer struct {
	metav1.TypeMeta `json:",inline"`
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`
	// +required
	Spec MinecraftServerSpec `json:"spec"`
	// +optional
	Status MinecraftServerStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

type MinecraftServerList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []MinecraftServer `json:"items"`
}

func init() {
	SchemeBuilder.Register(&MinecraftServer{}, &MinecraftServerList{})
}
