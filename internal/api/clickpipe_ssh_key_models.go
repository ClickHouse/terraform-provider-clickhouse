package api

const (
	// SSHKeyStatusPending is the initial status of a freshly created SSH key
	// resource, before connectivity has been validated.
	SSHKeyStatusPending = "pending"
	// SSHKeyStatusActive indicates the last validation succeeded.
	SSHKeyStatusActive = "active"
	// SSHKeyStatusFailed indicates the last validation failed.
	SSHKeyStatusFailed = "failed"
)

var SSHKeyStatuses = []string{
	SSHKeyStatusPending,
	SSHKeyStatusActive,
	SSHKeyStatusFailed,
}

const (
	// SSHKeyTypeEd25519 is an Ed25519 keypair, the server default.
	SSHKeyTypeEd25519 = "ed25519"
	// SSHKeyTypeECDSA is an ECDSA keypair on the NIST P-256 curve.
	SSHKeyTypeECDSA = "ecdsa"
	// SSHKeyTypeECDSAP384 is an ECDSA keypair on the NIST P-384 curve.
	SSHKeyTypeECDSAP384 = "ecdsa-p384"
	// SSHKeyTypeMLDSA44Ed25519 is a post-quantum composite keypair of ML-DSA-44
	// and Ed25519 (ssh-mldsa44-ed25519), accepted by OpenSSH 10.6 and later.
	SSHKeyTypeMLDSA44Ed25519 = "mldsa44-ed25519"
)

var SSHKeyTypes = []string{
	SSHKeyTypeEd25519,
	SSHKeyTypeECDSA,
	SSHKeyTypeECDSAP384,
	SSHKeyTypeMLDSA44Ed25519,
}

// CreateSSHKey is the request payload for creating an SSH key resource. The
// server generates the keypair (Ed25519 unless KeyType says otherwise) and
// returns the public key to install on the bastion; the private key never
// crosses the API boundary.
type CreateSSHKey struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Host        string `json:"host"`
	Port        int    `json:"port"`
	Username    string `json:"username"`
	KeyType     string `json:"keyType,omitempty"`
}

// SSHKey represents a standalone, service-scoped SSH key resource.
type SSHKey struct {
	ID              string  `json:"id,omitempty"`
	ServiceID       string  `json:"serviceId,omitempty"`
	Name            string  `json:"name,omitempty"`
	Description     string  `json:"description,omitempty"`
	Host            string  `json:"host,omitempty"`
	Port            int     `json:"port,omitempty"`
	Username        string  `json:"username,omitempty"`
	PublicKey       string  `json:"publicKey,omitempty"`
	Status          string  `json:"status,omitempty"`
	StatusMessage   string  `json:"statusMessage,omitempty"`
	LastValidatedAt *string `json:"lastValidatedAt,omitempty"`
	CreatedAt       string  `json:"createdAt,omitempty"`
	UpdatedAt       string  `json:"updatedAt,omitempty"`
}
