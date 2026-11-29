import { getAdminKey } from '../api'

export default function ModelAttribution() {
  return (
    <iframe
      title="模型归因"
      src={`${import.meta.env.BASE_URL}model-attribution/ui`}
      className="block h-[calc(100dvh-6rem)] min-h-[760px] w-full rounded-2xl border-0"
      referrerPolicy="no-referrer"
      onLoad={(event) => event.currentTarget.contentWindow?.postMessage(
        { type: 'codex2api-model-attribution-auth', key: getAdminKey() }, window.location.origin,
      )}
    />
  )
}
