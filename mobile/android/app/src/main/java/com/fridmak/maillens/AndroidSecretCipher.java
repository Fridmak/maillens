package com.fridmak.maillens;

import android.security.keystore.KeyGenParameterSpec;
import android.security.keystore.KeyProperties;

import java.security.KeyStore;

import javax.crypto.Cipher;
import javax.crypto.KeyGenerator;
import javax.crypto.SecretKey;
import javax.crypto.spec.GCMParameterSpec;

import mobile.SecretCipher;

/**
 * Implements the Go secret cipher with the Android Keystore.
 *
 * The AES-256 key is generated inside the Keystore and never leaves it, so a
 * copy of the app data directory (including secrets.db) cannot be decrypted on
 * another device or user. The alias is stable across app updates; deleting it
 * makes every stored MailLens secret unreadable, which the app reports as a
 * decrypt failure and asks the user to enter the password or key again.
 *
 * The key does not require user authentication: background digest runs must
 * open the database while the screen is off. Each value is sealed with a fresh
 * GCM nonce and the format is version(1) || nonce(12) || ciphertext+tag.
 */
final class AndroidSecretCipher implements SecretCipher {
    private static final String PROVIDER = "AndroidKeyStore";
    private static final String ALIAS = "maillens-secrets-v1";
    private static final String TRANSFORMATION = "AES/GCM/NoPadding";

    private static final byte FORMAT_VERSION = 1;
    private static final int NONCE_BYTES = 12;
    private static final int TAG_BITS = 128;

    /** Serializes first-use generation of the Keystore alias. */
    private static final Object KEY_LOCK = new Object();

    @Override
    public byte[] seal(byte[] plaintext) throws Exception {
        if (plaintext == null || plaintext.length == 0) {
            throw new IllegalArgumentException("secret is empty");
        }
        Cipher cipher = Cipher.getInstance(TRANSFORMATION);
        cipher.init(Cipher.ENCRYPT_MODE, key());
        byte[] nonce = cipher.getIV();
        if (nonce == null || nonce.length != NONCE_BYTES) {
            throw new IllegalStateException("unexpected GCM nonce");
        }
        byte[] sealed = cipher.doFinal(plaintext);
        byte[] out = new byte[1 + nonce.length + sealed.length];
        out[0] = FORMAT_VERSION;
        System.arraycopy(nonce, 0, out, 1, nonce.length);
        System.arraycopy(sealed, 0, out, 1 + nonce.length, sealed.length);
        return out;
    }

    @Override
    public byte[] open(byte[] ciphertext) throws Exception {
        if (ciphertext == null || ciphertext.length <= 1 + NONCE_BYTES + TAG_BITS / 8) {
            throw new IllegalArgumentException("ciphertext is too short");
        }
        if (ciphertext[0] != FORMAT_VERSION) {
            throw new IllegalArgumentException("unsupported ciphertext version");
        }
        Cipher cipher = Cipher.getInstance(TRANSFORMATION);
        cipher.init(Cipher.DECRYPT_MODE, key(),
                new GCMParameterSpec(TAG_BITS, ciphertext, 1, NONCE_BYTES));
        return cipher.doFinal(ciphertext, 1 + NONCE_BYTES,
                ciphertext.length - 1 - NONCE_BYTES);
    }

    /** Returns the app secret key, generating it once on first use. */
    private SecretKey key() throws Exception {
        synchronized (KEY_LOCK) {
            KeyStore store = KeyStore.getInstance(PROVIDER);
            store.load(null);
            if (!store.containsAlias(ALIAS)) {
                KeyGenerator generator = KeyGenerator.getInstance(KeyProperties.KEY_ALGORITHM_AES, PROVIDER);
                generator.init(new KeyGenParameterSpec.Builder(
                        ALIAS,
                        KeyProperties.PURPOSE_ENCRYPT | KeyProperties.PURPOSE_DECRYPT)
                        .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
                        .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
                        .setKeySize(256)
                        .setUserAuthenticationRequired(false)
                        .build());
                generator.generateKey();
            }
            KeyStore.Entry entry = store.getEntry(ALIAS, null);
            if (!(entry instanceof KeyStore.SecretKeyEntry)) {
                throw new IllegalStateException("keystore entry is not an AES key");
            }
            return ((KeyStore.SecretKeyEntry) entry).getSecretKey();
        }
    }
}
