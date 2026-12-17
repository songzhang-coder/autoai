import { getCurrentWorkspaceUserId } from '../WorkbenchRuntime'

type ChatWorkspaceFacade = {
  getUserId: () => string
}

export const chatWorkspaceFacade: ChatWorkspaceFacade = {
  getUserId: () => getCurrentWorkspaceUserId(),
}
