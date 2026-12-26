interface LibraryInfo {
 ID: string
 Name: string
 Startup?: boolean
 Hidden: boolean
 Encrypted: boolean
 Unavailable?: boolean
 Busy?: boolean
 Archived?: boolean
 Bytes?: number
}

type LibraryAction = 'create' | 'edit' | 'encrypt' | 'open' | 'list'
type LibraryInput = Partial<LibraryInfo> & {Password?: string, OldPassword?: string, Reveal?: boolean}
interface SessionReply { Book: LibraryInfo, Token: string }

function startupLibrary(list: LibraryInfo[]): LibraryInfo | undefined {
 const b=list.find(x=>x.Startup) || list.find(x=>x.ID==='public')
 if(b && !b.Encrypted && !b.Hidden && !b.Archived && !b.Unavailable && !b.Busy) return b
}
async function requestLibrary(op: LibraryAction, body: LibraryInput = {}): Promise<LibraryInfo | LibraryInfo[] | SessionReply> {
 const res=await fetch('/libraries',{method:'POST',headers:{'Content-Type':'application/json'},body:JSON.stringify({...body,Op:op})})
 const data=await res.json()
 if(!res.ok)throw Error(data.code || 'invalid')
 if(op==='list' && !Array.isArray(data))throw Error('invalid')
 if(op==='open' && (!data.Book || !data.Token || data.Book.ID!==body.ID))throw Error('invalid')
 return data
}
