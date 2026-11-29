let s:bundled_binary = 'slackbuf'

function! slackbuf#notify(method, args) abort
  if !get(s:, 'registered', v:false)
    let binary = exepath(expand(get(g:, 'slackbuf_binary', s:bundled_binary), 1))
    if empty(binary)
      throw 'slackbuf: executable not found'
    endif
    call goda#register('slackbuf', binary, {'version': 18})
    let s:registered = v:true
  endif
  return call('goda#notify', ['slackbuf', a:method] + a:args)
endfunction

function! slackbuf#event(id, kind, value) abort
  call luaeval("require('slackbuf').event(_A[1], _A[2], _A[3])", [a:id, a:kind, a:value])
endfunction
