// 用瀏覽器內建的 JSON <-> WebAuthn 轉換（parse*FromJSON / toJSON），不用另外裝套件。
// 後端（go-webauthn）回的是 { publicKey: {...} }，送回去的是 credential.toJSON()

export async function createPasskey(options: { publicKey: PublicKeyCredentialCreationOptionsJSON }) {
  const publicKey = PublicKeyCredential.parseCreationOptionsFromJSON(options.publicKey)
  const cred = (await navigator.credentials.create({ publicKey })) as PublicKeyCredential | null
  if (!cred) throw new Error('已取消')
  return cred.toJSON()
}

export async function getPasskey(options: { publicKey: PublicKeyCredentialRequestOptionsJSON }) {
  const publicKey = PublicKeyCredential.parseRequestOptionsFromJSON(options.publicKey)
  const cred = (await navigator.credentials.get({ publicKey })) as PublicKeyCredential | null
  if (!cred) throw new Error('已取消')
  return cred.toJSON()
}

// 使用者按取消、逾時都會丟 NotAllowedError，換成看得懂的訊息
export function passkeyErrorMessage(err: unknown, fallback: string) {
  if (err instanceof DOMException && err.name === 'NotAllowedError') return '已取消或逾時'
  if (err instanceof DOMException && err.name === 'InvalidStateError') return '這個裝置已經有這個帳號的 passkey 了'
  return (err as Error)?.message || fallback
}
