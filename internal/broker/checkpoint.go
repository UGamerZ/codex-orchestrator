package broker

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
)

// Kept in the trusted publisher directory, outside every agent's access.
type checkpointReceipt struct {
	SHA, Branch, ExpectedHead, Baseline, CorrectionBase string
	NormalizeLF                                         bool `json:",omitempty"`
}

var checkpointSHA = regexp.MustCompile(`^[a-f0-9]{40}$`)

func writeCheckpoint(root string, receipt checkpointReceipt) error {
	b, err := json.Marshal(receipt)
	if err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, "review-checkpoint.json"), b, 0600)
}

func loadCheckpoint(root string) (checkpointReceipt, error) {
	var receipt checkpointReceipt
	b, err := os.ReadFile(filepath.Join(root, "review-checkpoint.json"))
	if err != nil || json.Unmarshal(b, &receipt) != nil || !checkpointSHA.MatchString(receipt.SHA) {
		return receipt, fmt.Errorf("trusted review checkpoint is missing or does not match")
	}
	return receipt, nil
}

func readCheckpoint(root, sha, branch string) (checkpointReceipt, error) {
	receipt, err := loadCheckpoint(root)
	if err != nil || receipt.SHA != sha || receipt.Branch != branch {
		return receipt, fmt.Errorf("trusted review checkpoint is missing or does not match")
	}
	return receipt, nil
}

func checkpointForRequest(root string, r Request) checkpointReceipt {
	checkpoint := checkpointReceipt{Branch: r.Branch, ExpectedHead: r.ExpectedHead, Baseline: r.SHA, NormalizeLF: true}
	if r.ReviewCorrections {
		previous, err := loadCheckpoint(root)
		if err == nil && previous.Branch == r.Branch && previous.ExpectedHead == r.ExpectedHead && previous.Baseline == r.SHA {
			checkpoint.CorrectionBase = previous.SHA
		}
	}
	return checkpoint
}
