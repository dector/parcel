package space.dector.parcel.data

import android.content.Context
import android.security.keystore.KeyGenParameterSpec
import android.security.keystore.KeyProperties
import android.util.AtomicFile
import java.io.DataInputStream
import java.io.File
import java.io.FileNotFoundException
import java.io.IOException
import java.nio.ByteBuffer
import java.security.GeneralSecurityException
import java.security.KeyStore
import java.security.MessageDigest
import java.security.ProviderException
import javax.crypto.Cipher
import javax.crypto.KeyGenerator
import javax.crypto.SecretKey
import javax.crypto.spec.GCMParameterSpec
import kotlinx.coroutines.sync.Mutex

internal class BrowserSession(val token: String, val expiresAt: Long?) {
  fun isExpired() = expiresAt?.let { it <= System.currentTimeMillis() } ?: false
}

internal class BrowserSessionStore private constructor(
  path: File,
  private val keyAlias: String,
  origin: String,
) {
  val changes = Mutex()
  private val file = AtomicFile(path)
  private val associatedData = origin.toByteArray(Charsets.UTF_8)
  private var loaded = false
  private var session: BrowserSession? = null

  @Synchronized
  fun current(): BrowserSession? {
    if (!loaded) {
      session = try {
        read()
      } catch (_: IOException) {
        null
      } catch (_: GeneralSecurityException) {
        null
      } catch (_: ProviderException) {
        null
      }
      loaded = true
    }
    return session?.takeUnless { it.isExpired() }
  }

  @Synchronized
  fun replace(value: BrowserSession?) {
    try {
      if (value?.expiresAt == null) {
        session = value
        loaded = true
        removePersistedSession()
      } else {
        write(value, value.expiresAt)
        session = value
        loaded = true
      }
    } catch (_: IOException) {
      throw storageError()
    } catch (_: GeneralSecurityException) {
      throw storageError()
    } catch (_: ProviderException) {
      throw storageError()
    }
  }

  @Synchronized
  fun refresh(used: BrowserSession, updated: BrowserSession) {
    // Parcel renews the same token. Ignore stale responses after a sign-in or sign-out.
    val previous = current() ?: return
    if (previous.token == used.token && updated.token == used.token && previous.expiresAt != updated.expiresAt) {
      replace(updated)
    }
  }

  @Synchronized
  fun invalidate(used: BrowserSession) {
    if (session?.token == used.token) replace(null)
  }

  private fun keyStore(): KeyStore = KeyStore.getInstance(KEYSTORE).apply { load(null) }

  private fun read(): BrowserSession? {
    val (iv, encrypted) = DataInputStream(file.openRead()).use { input ->
      if (input.readUnsignedByte() != FORMAT_VERSION) return null
      val nonce = ByteArray(IV_BYTES).also(input::readFully)
      val length = input.readUnsignedShort()
      if (length !in 25..536) return null // Expiry (8), token (1–512), and GCM tag (16).
      val ciphertext = ByteArray(length).also(input::readFully)
      if (input.read() != -1) return null
      nonce to ciphertext
    }
    val key = keyStore().getKey(keyAlias, null) as? SecretKey ?: return null
    val cipher = Cipher.getInstance(CIPHER)
    cipher.init(Cipher.DECRYPT_MODE, key, GCMParameterSpec(TAG_BITS, iv))
    cipher.updateAAD(associatedData)
    val plain = ByteBuffer.wrap(cipher.doFinal(encrypted))
    val expiresAt = plain.long
    val token = ByteArray(plain.remaining()).also { plain.get(it) }.toString(Charsets.UTF_8)
    if (!tokenPattern.matches(token)) return null
    return BrowserSession(token, expiresAt).takeUnless { it.isExpired() }
  }

  private fun write(value: BrowserSession, expiresAt: Long) {
    val key = keyStore().getKey(keyAlias, null) as? SecretKey ?: KeyGenerator
      .getInstance(KeyProperties.KEY_ALGORITHM_AES, KEYSTORE).run {
        init(
          KeyGenParameterSpec.Builder(keyAlias, KeyProperties.PURPOSE_ENCRYPT or KeyProperties.PURPOSE_DECRYPT)
            .setBlockModes(KeyProperties.BLOCK_MODE_GCM)
            .setEncryptionPaddings(KeyProperties.ENCRYPTION_PADDING_NONE)
            .setKeySize(256)
            .build(),
        )
        generateKey()
      }
    val cipher = Cipher.getInstance(CIPHER)
    cipher.init(Cipher.ENCRYPT_MODE, key)
    cipher.updateAAD(associatedData)
    val token = value.token.toByteArray(Charsets.UTF_8)
    val plain = ByteBuffer.allocate(Long.SIZE_BYTES + token.size).putLong(expiresAt).put(token).array()
    val encrypted = cipher.doFinal(plain)
    val record = ByteBuffer.allocate(1 + IV_BYTES + Short.SIZE_BYTES + encrypted.size)
      .put(FORMAT_VERSION.toByte()).put(cipher.iv).putShort(encrypted.size.toShort()).put(encrypted).array()
    val stream = file.startWrite()
    try {
      stream.write(record)
      file.finishWrite(stream)
    } catch (error: IOException) {
      file.failWrite(stream)
      throw error
    }
  }

  private fun removePersistedSession() {
    file.delete()
    try {
      file.openRead().close()
    } catch (_: FileNotFoundException) {
      return
    }
    // If the filesystem wouldn't remove the record, make the ciphertext unusable.
    keyStore().deleteEntry(keyAlias)
  }

  private fun storageError() = ParcelException("Could not update the securely stored Parcel session.")

  companion object {
    private const val KEYSTORE = "AndroidKeyStore"
    private const val CIPHER = "AES/GCM/NoPadding"
    private const val FORMAT_VERSION = 1
    private const val IV_BYTES = 12
    private const val TAG_BITS = 128
    private val stores = mutableMapOf<File, BrowserSessionStore>()

    @Synchronized
    fun forOrigin(context: Context, origin: String): BrowserSessionStore {
      val id = MessageDigest.getInstance("SHA-256").digest(origin.toByteArray(Charsets.UTF_8))
        .joinToString("") { "%02x".format(it.toInt() and 0xff) }
      val name = "parcel-browser-session-$id"
      val path = File(context.noBackupFilesDir, name)
      return stores.getOrPut(path) { BrowserSessionStore(path, name, origin) }
    }
  }
}
