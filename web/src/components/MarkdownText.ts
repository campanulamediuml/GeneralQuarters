import { defineComponent, h } from 'vue'
import { RouterLink } from 'vue-router'
import { inlineTokens } from '../markdown'

export default defineComponent({
  name: 'MarkdownText',
  props: { text: { type: String, required: true } },
  setup(props) {
    return () => inlineTokens(props.text).map((token) => {
      if (token.type === 'code') return h('code', token.text)
      if (token.type === 'strong') return h('strong', token.text)
      if (token.type === 'link') {
        if (token.href.startsWith('/')) return h(RouterLink, { to: token.href }, { default: () => token.text })
        if (/^https?:\/\//.test(token.href)) {
          return h('a', { href: token.href, target: '_blank', rel: 'noreferrer' }, token.text)
        }
        return h('span', { class: 'document-reference', title: `项目文档：${token.href}` }, token.text)
      }
      return token.text
    })
  },
})
