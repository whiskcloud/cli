//purity:shell

package release

import (
	"crypto/ed25519"
	"crypto/mldsa"
	"crypto/rand"
	"encoding/base64"
	"errors"

	"github.com/samber/lo"
)

func GenerateKey() (Keypair, error) {
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return Keypair{}, err
	}
	return keypairOf(priv, pub), nil
}

func PublicKey(privateB64 string) (string, error) {
	key, err := ed25519Private(privateB64)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(key.Public().(ed25519.PublicKey)), nil
}

func Sign(privateB64 string, data []byte) (string, error) {
	key, err := ed25519Private(privateB64)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(ed25519.Sign(key, data)), nil
}

func Verify(publicB64 string, data []byte, signatureB64 string) (verified bool, err error) {
	in, err := verifyInputOf(publicB64, signatureB64)
	if err != nil {
		return false, err
	}
	if in.skip {
		return false, nil
	}
	return verdict(ed25519.Verify(in.pub, data, in.sig))
}

func VerifyAny(publics []string, data []byte, signatureB64 string) (bool, error) {
	return AnyVerified(lo.Map(Pinned(publics), func(k string, _ int) error {
		_, err := Verify(k, data, signatureB64)
		return err
	}))
}

func GenerateMLDSAKey() (Keypair, error) {
	k, err := mldsa.GenerateKey(mldsa.MLDSA65())
	if err != nil {
		return Keypair{}, err
	}
	return keypairOf(k.Bytes(), k.PublicKey().Bytes()), nil
}

func mldsaKey(privateB64 string) (*mldsa.PrivateKey, error) {
	seed, err := mldsaSeed(privateB64)
	if err != nil {
		return nil, err
	}
	k, err := mldsa.NewPrivateKey(mldsa.MLDSA65(), seed)
	if err != nil {
		return nil, errBadMLDSAKey
	}
	return k, nil
}

func PublicKeyMLDSA(privateB64 string) (string, error) {
	k, err := mldsaKey(privateB64)
	if err != nil {
		return "", err
	}
	return base64.StdEncoding.EncodeToString(k.PublicKey().Bytes()), nil
}

func SignMLDSA(privateB64 string, sums []byte) (string, error) {
	k, err := mldsaKey(privateB64)
	if err != nil {
		return "", err
	}
	sig, err := k.Sign(rand.Reader, sums, &mldsa.Options{Context: mldsaContextText})
	if err != nil {
		return "", err
	}
	return mldsaSignatureLine(sig), nil
}

func VerifyMLDSA(publicB64 string, sums []byte) error {
	raw, err := mldsaPublicRaw(publicB64)
	if err != nil {
		return err
	}
	pub, err := mldsa.NewPublicKey(mldsa.MLDSA65(), raw)
	if err != nil {
		return errors.New("the embedded ML-DSA release public key is not an ML-DSA-65 key")
	}
	return anyVerifies(mldsaSignatures(sums), func(signed, sig []byte) error {
		return mldsa.Verify(pub, signed, sig, &mldsa.Options{Context: mldsaContextText})
	})
}
