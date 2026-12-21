// Shrinks a picture in the browser before it is encrypted (the server can't resize what it can't
// read). Drawing to a canvas also drops EXIF metadata; browsers apply the EXIF orientation when
// decoding. GIFs are left alone (animation).

export const isImageFile = (file) => /^image\/(png|jpeg|gif|webp)$/.test(file.type)

export async function shrinkImage(file, maxPx, quality = 0.85) {
  if (!isImageFile(file) || file.type === 'image/gif' || typeof createImageBitmap !== 'function') return file
  let bmp
  try {
    bmp = await createImageBitmap(file, { imageOrientation: 'from-image' })
  } catch {
    return file
  }
  const scale = Math.min(1, maxPx / Math.max(bmp.width, bmp.height))
  const w = Math.max(1, Math.round(bmp.width * scale))
  const h = Math.max(1, Math.round(bmp.height * scale))
  const canvas = document.createElement('canvas')
  canvas.width = w
  canvas.height = h
  canvas.getContext('2d').drawImage(bmp, 0, 0, w, h)
  bmp.close?.()
  const type = file.type === 'image/png' ? 'image/png' : 'image/jpeg'
  const blob = await new Promise((resolve) => canvas.toBlob(resolve, type, quality))
  if (!blob) return file
  const ext = type === 'image/png' ? '.png' : '.jpg'
  const name = file.name.replace(/\.[^.]*$/, '') + ext
  return new File([blob], name, { type })
}
