// Optional example pack. All references are local to a single atomic request.
export const starter=[
  {op:'tag.create',as:'work',tag:{name:'作品'}},
  {op:'tag.create',as:'person',tag:{name:'人物'}},
  {op:'tag.create',as:'note',tag:{name:'笔记'}},
  {op:'tag.create',as:'book',tag:{name:'图书',parent:'$work'}},
  ...[
    {owner:'$work',name:'发布日期',kind:'date',mode:'single'},
    {owner:'$work',name:'作者',kind:'reference',mode:'list',target:'$person',reverse:'创作的作品',extras:['署名','分工']},
    {owner:'$book',name:'出版社',kind:'text',mode:'single'},
    {owner:'$person',name:'别名',kind:'text',mode:'set'},
    {owner:'$note',name:'正文',kind:'long',mode:'single'},
    {owner:'$note',name:'相关收藏',kind:'reference',mode:'set',reverse:'相关笔记'}
  ].map(property=>({op:'property.create',property}))
]
